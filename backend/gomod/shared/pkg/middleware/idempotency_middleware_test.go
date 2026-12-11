package middleware_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"goshop/shared/pkg/middleware"
	"goshop/shared/testutils"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newInMemMockCache() *testutils.MockRedisCacheService {
	var mu sync.Mutex
	store := make(map[string][]byte)

	return &testutils.MockRedisCacheService{
		GetFunc: func(key string, dest any) error {
			mu.Lock()
			raw, ok := store[key]
			mu.Unlock()
			if !ok {
				return errors.New("cache miss")
			}
			return json.Unmarshal(raw, dest)
		},
		SetFunc: func(key string, value any, _ time.Duration) error {
			raw, err := json.Marshal(value)
			if err != nil {
				return err
			}
			mu.Lock()
			store[key] = raw
			mu.Unlock()
			return nil
		},
		SetNXFunc: func(key string, value any, _ time.Duration) (bool, error) {
			raw, err := json.Marshal(value)
			if err != nil {
				return false, err
			}
			mu.Lock()
			defer mu.Unlock()
			if _, exists := store[key]; exists {
				return false, nil
			}
			store[key] = raw
			return true, nil
		},
		DelFunc: func(key string) error {
			mu.Lock()
			delete(store, key)
			mu.Unlock()
			return nil
		},
	}
}

func TestIdempotencyMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)

	t.Run("Replays completed response and blocks double-submit", func(t *testing.T) {
		mockCache := newInMemMockCache()
		var calls atomic.Int32

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			n := calls.Add(1)
			c.JSON(http.StatusCreated, gin.H{"order_seq": n})
		})

		body := `{"items":[{"product_uuid":"abc","quantity":1}]}`

		// First submit executes handler.
		req1 := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(body))
		req1.Header.Set("Idempotency-Key", "idem-key-001")
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)

		require.Equal(t, http.StatusCreated, w1.Code)
		assert.Empty(t, w1.Header().Get("X-Idempotency-Replayed"))
		assert.Equal(t, int32(1), calls.Load())

		// Second submit with same key + payload replays cached response without re-running handler.
		req2 := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(body))
		req2.Header.Set("Idempotency-Key", "idem-key-001")
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)

		require.Equal(t, http.StatusCreated, w2.Code)
		assert.Equal(t, "true", w2.Header().Get("X-Idempotency-Replayed"))
		assert.Equal(t, w1.Body.String(), w2.Body.String())
		assert.Equal(t, int32(1), calls.Load())
	})

	t.Run("Concurrent double-submit burst executes handler exactly once", func(t *testing.T) {
		mockCache := newInMemMockCache()
		var calls atomic.Int32

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			calls.Add(1)
			time.Sleep(30 * time.Millisecond)
			c.JSON(http.StatusCreated, gin.H{"order_id": "ORD-ONCE"})
		})

		const concurrency = 20
		start := make(chan struct{})
		var wg sync.WaitGroup
		var count201, count409, countOther atomic.Int32

		for range concurrency {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
				req.RemoteAddr = "203.0.113.50:1234"
				req.Header.Set("Idempotency-Key", "idem-concurrent-burst")
				w := httptest.NewRecorder()
				r.ServeHTTP(w, req)
				switch w.Code {
				case http.StatusCreated:
					count201.Add(1)
				case http.StatusConflict:
					count409.Add(1)
				default:
					countOther.Add(1)
				}
			}()
		}

		close(start)
		wg.Wait()

		assert.Equal(t, int32(1), calls.Load(), "handler must execute exactly once under 20x concurrent double-submit")
		assert.Equal(t, int32(0), countOther.Load(), "no 5xx or unexpected status codes allowed")
		assert.Equal(t, int32(concurrency), count201.Load()+count409.Load())
		assert.GreaterOrEqual(t, count201.Load(), int32(1))
	})

	t.Run("Isolates identical Idempotency-Key across different authenticated users", func(t *testing.T) {
		mockCache := newInMemMockCache()
		authSvc := &stubTokenService{
			users: map[string]string{
				"tok-alice": "11111111-1111-1111-1111-111111111111",
				"tok-bob":   "22222222-2222-2222-2222-222222222222",
			},
		}
		var calls atomic.Int32

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
			AuthService:  authSvc,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			calls.Add(1)
			c.JSON(http.StatusCreated, gin.H{"auth": c.GetHeader("Authorization")})
		})

		sharedKey := "same-client-generated-key"
		reqAlice := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
		reqAlice.Header.Set("Authorization", "Bearer tok-alice")
		reqAlice.Header.Set("Idempotency-Key", sharedKey)
		wAlice := httptest.NewRecorder()
		r.ServeHTTP(wAlice, reqAlice)
		require.Equal(t, http.StatusCreated, wAlice.Code)
		assert.Contains(t, wAlice.Body.String(), "tok-alice")

		reqBob := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
		reqBob.Header.Set("Authorization", "Bearer tok-bob")
		reqBob.Header.Set("Idempotency-Key", sharedKey)
		wBob := httptest.NewRecorder()
		r.ServeHTTP(wBob, reqBob)
		require.Equal(t, http.StatusCreated, wBob.Code)
		assert.Empty(t, wBob.Header().Get("X-Idempotency-Replayed"))
		assert.Contains(t, wBob.Body.String(), "tok-bob")
		assert.Equal(t, int32(2), calls.Load(), "Bob must not receive Alice's cached response")
	})

	t.Run("Rejects same Idempotency-Key with different payload (422)", func(t *testing.T) {
		mockCache := newInMemMockCache()

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			c.JSON(http.StatusCreated, gin.H{"ok": true})
		})

		req1 := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
		req1.Header.Set("X-Idempotency-Key", "idem-key-mismatch")
		w1 := httptest.NewRecorder()
		r.ServeHTTP(w1, req1)
		require.Equal(t, http.StatusCreated, w1.Code)

		req2 := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":2}`))
		req2.Header.Set("X-Idempotency-Key", "idem-key-mismatch")
		w2 := httptest.NewRecorder()
		r.ServeHTTP(w2, req2)
		assert.Equal(t, http.StatusUnprocessableEntity, w2.Code)
		assert.Contains(t, w2.Body.String(), "IDEMPOTENCY_KEY_PAYLOAD_MISMATCH")
	})

	t.Run("Rejects overly long Idempotency-Key (>128 chars) with 400", func(t *testing.T) {
		mockCache := newInMemMockCache()

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			c.Status(http.StatusCreated)
		})

		req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
		req.Header.Set("Idempotency-Key", strings.Repeat("a", 129))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusBadRequest, w.Code)
	})

	t.Run("Returns 409 Conflict when same key is already in-flight", func(t *testing.T) {
		mockCache := &testutils.MockRedisCacheService{
			GetFunc: func(string, any) error { return errors.New("miss") },
			SetNXFunc: func(string, any, time.Duration) (bool, error) {
				return false, nil // lock already held
			},
		}

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			c.Status(http.StatusCreated)
		})

		req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
		req.Header.Set("Idempotency-Key", "idem-in-flight")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusConflict, w.Code)
	})

	t.Run("Does not cache 5xx or 429 responses so caller can safely retry", func(t *testing.T) {
		mockCache := newInMemMockCache()
		var attempt atomic.Int32

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			switch attempt.Add(1) {
			case 1:
				c.JSON(http.StatusInternalServerError, gin.H{"error": "transient"})
			case 2:
				c.JSON(http.StatusTooManyRequests, gin.H{"error": "throttled"})
			default:
				c.JSON(http.StatusCreated, gin.H{"ok": true})
			}
		})

		for i, want := range []int{http.StatusInternalServerError, http.StatusTooManyRequests, http.StatusCreated} {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
			req.Header.Set("Idempotency-Key", "idem-retry-transient")
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			require.Equal(t, want, w.Code, "attempt %d", i+1)
		}
		assert.Equal(t, int32(3), attempt.Load())
	})

	t.Run("Fails open when Redis is unavailable", func(t *testing.T) {
		mockCache := &testutils.MockRedisCacheService{
			GetFunc:   func(string, any) error { return errors.New("redis down") },
			SetNXFunc: func(string, any, time.Duration) (bool, error) { return false, errors.New("redis down") },
		}

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			c.Status(http.StatusCreated)
		})

		req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
		req.Header.Set("Idempotency-Key", "idem-redis-down")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)

		assert.Equal(t, http.StatusCreated, w.Code)
	})

	t.Run("Passes through requests without Idempotency-Key header", func(t *testing.T) {
		mockCache := newInMemMockCache()
		var calls atomic.Int32

		r := gin.New()
		r.Use(middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: mockCache,
		}))
		r.POST("/api/v1/orders", func(c *gin.Context) {
			calls.Add(1)
			c.Status(http.StatusCreated)
		})

		for range 2 {
			req := httptest.NewRequest(http.MethodPost, "/api/v1/orders", bytes.NewBufferString(`{"qty":1}`))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, req)
			assert.Equal(t, http.StatusCreated, w.Code)
		}
		assert.Equal(t, int32(2), calls.Load())
	})
}
