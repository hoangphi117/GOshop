package middleware_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"goshop/shared/pkg/auth"
	"goshop/shared/pkg/middleware"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubTokenService struct {
	auth.TokenService
	users map[string]string
}

func (s *stubTokenService) ParseToken(tokenString string) (*jwt.Token, jwt.MapClaims, error) {
	if u, ok := s.users[tokenString]; ok {
		return &jwt.Token{Valid: true}, jwt.MapClaims{"user_uuid": u}, nil
	}
	return nil, nil, context.DeadlineExceeded
}

func dialTestRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "127.0.0.1:6379"
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:        addr,
		Password:    os.Getenv("REDIS_PASSWORD"),
		DialTimeout: 500 * time.Millisecond,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		t.Skipf("skipping real Redis Lua token bucket test (Redis unavailable at %s: %v)", addr, err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func TestAdaptiveRateLimiterMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("Sets X-RateLimit headers and returns 429 with Retry-After on burst exhaustion", func(t *testing.T) {
		limiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
			PublicRatePerSec: 1,
			PublicBurst:      2,
			MaxInFlight:      50,
		}, nil)

		r := gin.New()
		r.Use(limiter.Middleware())
		r.GET("/api/v1/products", func(c *gin.Context) {
			c.Status(http.StatusOK)
		})

		ip := "203.0.113.10:1234"
		for i := range 2 {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
			req.RemoteAddr = ip
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, http.StatusOK, w.Code, "request %d should pass", i+1)
			assert.Equal(t, "2", w.Header().Get("X-RateLimit-Limit"))
			assert.NotEmpty(t, w.Header().Get("X-RateLimit-Remaining"))
			assert.NotEmpty(t, w.Header().Get("X-RateLimit-Reset"))
		}

		// 3rd immediate request exhausts burst=2 -> 429 + Retry-After
		req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
		req.RemoteAddr = ip
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "1", w.Header().Get("Retry-After"))
		assert.Contains(t, w.Body.String(), "TOO_MANY_REQUESTS")
	})

	t.Run("Isolates authenticated users sharing the same NAT IP", func(t *testing.T) {
		authSvc := &stubTokenService{
			users: map[string]string{
				"tok-alice": "11111111-1111-1111-1111-111111111111",
				"tok-bob":   "22222222-2222-2222-2222-222222222222",
			},
		}
		limiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
			AuthService:    authSvc,
			UserRatePerSec: 1,
			UserBurst:      1,
			MaxInFlight:    50,
		}, nil)

		r := gin.New()
		r.Use(limiter.Middleware())
		r.GET("/api/v1/orders", func(c *gin.Context) { c.Status(http.StatusOK) })

		sharedIP := "198.51.100.7:5555"

		// Alice uses her 1 token.
		req1 := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
		req1.RemoteAddr = sharedIP
		req1.Header.Set("Authorization", "Bearer tok-alice")
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		assert.Equal(t, http.StatusOK, w1.Code)

		// Alice's 2nd immediate request is throttled.
		req2 := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
		req2.RemoteAddr = sharedIP
		req2.Header.Set("Authorization", "Bearer tok-alice")
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		assert.Equal(t, http.StatusTooManyRequests, w2.Code)

		// Bob on the exact same IP still has his own fresh bucket -> 200 OK.
		req3 := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
		req3.RemoteAddr = sharedIP
		req3.Header.Set("Authorization", "Bearer tok-bob")
		w3 := httptest.NewRecorder()
		r.ServeHTTP(w3, req3)
		assert.Equal(t, http.StatusOK, w3.Code)
	})

	t.Run("Adaptive scaling reduces limit to 50% (elevated) and 25% (critical) under in-flight pressure", func(t *testing.T) {
		// MaxInFlight=5:
		//   3rd concurrent request -> 3/5 = 60% -> elevated (50% of burst=100 => 50)
		//   4th concurrent request -> 4/5 = 80% -> critical (25% of burst=100 => 25)
		limiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
			PublicRatePerSec: 100,
			PublicBurst:      100,
			MaxInFlight:      5,
		}, nil)

		entered := make(chan struct{}, 5)
		release := make(chan struct{})

		r := gin.New()
		r.Use(limiter.Middleware())
		r.GET("/api/v1/slow", func(c *gin.Context) {
			entered <- struct{}{}
			<-release
			c.Status(http.StatusOK)
		})

		var wg sync.WaitGroup
		fireHolder := func(ip string) {
			wg.Add(1)
			go func() {
				defer wg.Done()
				req := httptest.NewRequest(http.MethodGet, "/api/v1/slow", nil)
				req.RemoteAddr = ip
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
			}()
			<-entered
		}

		// Hold 2 in-flight requests (40% = normal).
		fireHolder("198.51.100.1:1001")
		fireHolder("198.51.100.2:1002")

		// Probe 3rd concurrent request (3/5 = 60% -> elevated, limit=50).
		rFast := gin.New()
		rFast.Use(limiter.Middleware())
		rFast.GET("/api/v1/probe", func(c *gin.Context) { c.Status(http.StatusOK) })

		reqElev := httptest.NewRequest(http.MethodGet, "/api/v1/probe", nil)
		reqElev.RemoteAddr = "198.51.100.3:1003"
		wElev := httptest.NewRecorder()
		rFast.ServeHTTP(wElev, reqElev)
		assert.Equal(t, http.StatusOK, wElev.Code)
		assert.Equal(t, "elevated", wElev.Header().Get("X-RateLimit-Adaptive"))
		assert.Equal(t, "50", wElev.Header().Get("X-RateLimit-Limit"))

		// Hold 3rd in-flight request, then probe 4th (4/5 = 80% -> critical, limit=25).
		fireHolder("198.51.100.4:1004")
		reqCrit := httptest.NewRequest(http.MethodGet, "/api/v1/probe", nil)
		reqCrit.RemoteAddr = "198.51.100.5:1005"
		wCrit := httptest.NewRecorder()
		rFast.ServeHTTP(wCrit, reqCrit)
		assert.Equal(t, http.StatusOK, wCrit.Code)
		assert.Equal(t, "critical", wCrit.Header().Get("X-RateLimit-Adaptive"))
		assert.Equal(t, "25", wCrit.Header().Get("X-RateLimit-Limit"))

		close(release)
		wg.Wait()
	})

	t.Run("Adaptive load shedding rejects with 429 and Retry-After when MaxInFlight is saturated", func(t *testing.T) {
		limiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
			PublicRatePerSec: 100,
			PublicBurst:      100,
			MaxInFlight:      1, // 1st concurrent request reaches 100% -> sheds immediately
		}, nil)

		r := gin.New()
		r.Use(limiter.Middleware())
		r.GET("/api/v1/catalog", func(c *gin.Context) {
			time.Sleep(10 * time.Millisecond)
			c.Status(http.StatusOK)
		})

		req := httptest.NewRequest(http.MethodGet, "/api/v1/catalog", nil)
		req.RemoteAddr = "203.0.113.99:9999"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusTooManyRequests, w.Code)
		assert.Equal(t, "1", w.Header().Get("Retry-After"))
		assert.Equal(t, "shedding", w.Header().Get("X-RateLimit-Adaptive"))
	})

	t.Run("Fails open to local limiter when Redis is unreachable", func(t *testing.T) {
		deadRedis := redis.NewClient(&redis.Options{
			Addr:        "127.0.0.1:1",
			DialTimeout: 50 * time.Millisecond,
			MaxRetries:  0,
		})
		defer func() { _ = deadRedis.Close() }()

		limiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
			RedisClient:      deadRedis,
			PublicRatePerSec: 10,
			PublicBurst:      5,
			MaxInFlight:      50,
		}, nil)

		r := gin.New()
		r.Use(limiter.Middleware())
		r.GET("/api/v1/products", func(c *gin.Context) { c.Status(http.StatusOK) })

		req := httptest.NewRequest(http.MethodGet, "/api/v1/products", nil)
		req.RemoteAddr = "203.0.113.77:1234"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusOK, w.Code)
	})

	t.Run("Healthz bypasses rate limiting", func(t *testing.T) {
		limiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
			MaxInFlight: 1,
		}, nil)

		r := gin.New()
		r.Use(limiter.Middleware())
		r.GET("/api/v1/healthz", func(c *gin.Context) { c.Status(http.StatusOK) })

		req := httptest.NewRequest(http.MethodGet, "/api/v1/healthz", nil)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		assert.Equal(t, http.StatusOK, w.Code)
	})
}

func TestAdaptiveRateLimiter_RedisTokenBucketLua(t *testing.T) {
	gin.SetMode(gin.TestMode)
	rdb := dialTestRedis(t)

	// Deterministic clock to verify exact Lua token refill & Retry-After math.
	var nowUnixMs atomic.Int64
	baseNow := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	nowUnixMs.Store(baseNow.UnixMilli())
	nowFn := func() time.Time { return time.UnixMilli(nowUnixMs.Load()) }

	userUUID := uuid.NewString()
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(), "rl:tb:user:"+userUUID).Err()
	})

	authSvc := &stubTokenService{
		users: map[string]string{"tok-lua": userUUID},
	}

	// Simulate 2 separate API Gateway instances (api-blue & api-green) sharing one Redis bucket.
	// UserRatePerSec=1, UserBurst=3 => 3 immediate requests pass, 4th gets 429 Retry-After: 1,
	// advancing clock +1.1s refills 1 token => 5th passes.
	limiterBlue := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
		RedisClient:    rdb,
		AuthService:    authSvc,
		UserRatePerSec: 1,
		UserBurst:      3,
		MaxInFlight:    100,
		NowFunc:        nowFn,
	}, nil)
	limiterGreen := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
		RedisClient:    rdb,
		AuthService:    authSvc,
		UserRatePerSec: 1,
		UserBurst:      3,
		MaxInFlight:    100,
		NowFunc:        nowFn,
	}, nil)

	rBlue := gin.New()
	rBlue.Use(limiterBlue.Middleware())
	rBlue.GET("/api/v1/orders", func(c *gin.Context) { c.Status(http.StatusOK) })

	rGreen := gin.New()
	rGreen.Use(limiterGreen.Middleware())
	rGreen.GET("/api/v1/orders", func(c *gin.Context) { c.Status(http.StatusOK) })

	doReq := func(engine *gin.Engine) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/api/v1/orders", nil)
		req.RemoteAddr = "198.51.100.88:4444"
		req.Header.Set("Authorization", "Bearer tok-lua")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, req)
		return w
	}

	// Alternate across Blue and Green gateways: both draw from the SAME Redis Lua bucket.
	w1 := doReq(rBlue)
	require.Equal(t, http.StatusOK, w1.Code)
	assert.Equal(t, "2", w1.Header().Get("X-RateLimit-Remaining"))

	w2 := doReq(rGreen)
	require.Equal(t, http.StatusOK, w2.Code)
	assert.Equal(t, "1", w2.Header().Get("X-RateLimit-Remaining"))

	w3 := doReq(rBlue)
	require.Equal(t, http.StatusOK, w3.Code)
	assert.Equal(t, "0", w3.Header().Get("X-RateLimit-Remaining"))

	// 4th request on Green sees 0 remaining tokens -> 429 + Retry-After: 1.
	w4 := doReq(rGreen)
	require.Equal(t, http.StatusTooManyRequests, w4.Code)
	assert.Equal(t, "1", w4.Header().Get("Retry-After"))
	assert.Equal(t, "0", w4.Header().Get("X-RateLimit-Remaining"))

	// Advance clock by 1.1s -> Lua refills 1 token -> 5th request passes.
	nowUnixMs.Store(baseNow.Add(1100 * time.Millisecond).UnixMilli())
	w5 := doReq(rBlue)
	require.Equal(t, http.StatusOK, w5.Code, fmt.Sprintf("expected refill pass, got body: %s", w5.Body.String()))
	assert.Equal(t, "0", w5.Header().Get("X-RateLimit-Remaining"))
}
