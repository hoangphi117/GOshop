package middleware

import (
	"context"
	"crypto/subtle"
	_ "embed"
	"fmt"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"goshop/shared/pkg/auth"
	"goshop/shared/pkg/cache"
	"goshop/shared/pkg/utils"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"
)

//go:embed scripts/token_bucket.lua
var tokenBucketLua string

var tokenBucketScript = redis.NewScript(tokenBucketLua)

// AdaptiveRateLimitConfig configures the distributed Redis Token Bucket
// rate limiter with adaptive in-flight load shedding for small-footprint hosts.
type AdaptiveRateLimitConfig struct {
	// RedisClient runs the atomic Lua token bucket. When nil, the limiter
	// falls back to the local in-memory rate.Limiter.
	RedisClient *redis.Client
	// AuthService optionally extracts the authenticated user UUID from the
	// Authorization Bearer JWT so rate limits are scoped per-user rather than
	// sharing a single NAT IP bucket.
	AuthService auth.TokenService
	// Logger receives throttled rate-limit warning logs (may be nil).
	Logger *zerolog.Logger
	// MaxInFlight is the hard concurrency ceiling before adaptive shedding
	// kicks in (defaults to ADAPTIVE_MAX_INFLIGHT env or 120 for 1 vCPU VPS).
	MaxInFlight int64
	// PublicRatePerSec / PublicBurst override env defaults when > 0.
	PublicRatePerSec int
	PublicBurst      int
	// UserRatePerSec / UserBurst override env defaults for authenticated users.
	UserRatePerSec int
	UserBurst      int
	// InternalRatePerSec / InternalBurst apply to trusted internal API-key calls.
	InternalRatePerSec int
	InternalBurst      int
	// NowFunc allows deterministic time injection in unit tests.
	NowFunc func() time.Time
}

// AdaptiveRateLimiter holds runtime concurrency state for adaptive throttling.
type AdaptiveRateLimiter struct {
	cfg      AdaptiveRateLimitConfig
	inFlight atomic.Int64
}

// NewAdaptiveRateLimiter constructs an AdaptiveRateLimiter using the provided
// cache service (extracting *redis.Client when available).
func NewAdaptiveRateLimiter(cfg AdaptiveRateLimitConfig, cacheService cache.RedisCacheService) *AdaptiveRateLimiter {
	if cfg.RedisClient == nil && cacheService != nil {
		if provider, ok := cacheService.(cache.RedisClientProvider); ok {
			cfg.RedisClient = provider.RedisClient()
		}
	}
	if cfg.MaxInFlight <= 0 {
		cfg.MaxInFlight = int64(utils.GetIntEnv("ADAPTIVE_MAX_INFLIGHT", 120))
	}
	if cfg.NowFunc == nil {
		cfg.NowFunc = time.Now
	}
	return &AdaptiveRateLimiter{cfg: cfg}
}

// InFlight returns the current number of active in-flight HTTP requests.
func (a *AdaptiveRateLimiter) InFlight() int64 {
	return a.inFlight.Load()
}

// adaptiveScale shrinks the token refill rate and burst capacity as in-flight
// concurrency rises, protecting a 1 vCPU host from burst/bot overload.
func (a *AdaptiveRateLimiter) adaptiveScale(currentInFlight int64) (scale float64, level string) {
	maxInFlight := a.cfg.MaxInFlight
	if maxInFlight <= 0 {
		return 1.0, "normal"
	}
	ratio := float64(currentInFlight) / float64(maxInFlight)
	switch {
	case ratio >= 1.0:
		return 0, "shedding"
	case ratio >= 0.80:
		return 0.25, "critical"
	case ratio >= 0.50:
		return 0.50, "elevated"
	default:
		return 1.0, "normal"
	}
}

func (a *AdaptiveRateLimiter) resolveRates(isInternal bool, isAuthenticated bool) (ratePerSec float64, burst float64) {
	if isInternal {
		sec := a.cfg.InternalRatePerSec
		if sec <= 0 {
			sec = utils.GetIntEnv("RATE_LIMITER_INTERNAL_SEC", 5000)
		}
		b := a.cfg.InternalBurst
		if b <= 0 {
			b = utils.GetIntEnv("RATE_LIMITER_INTERNAL_BURST", 10000)
		}
		return float64(sec), float64(b)
	}
	if isAuthenticated {
		sec := a.cfg.UserRatePerSec
		if sec <= 0 {
			sec = utils.GetIntEnv("RATE_LIMITER_USER_SEC", utils.GetIntEnv("RATE_LIMITER_PUBLIC_SEC", utils.GetIntEnv("RATE_LIMITER_REQUESTS_SEC", 100)))
		}
		b := a.cfg.UserBurst
		if b <= 0 {
			b = utils.GetIntEnv("RATE_LIMITER_USER_BURST", utils.GetIntEnv("RATE_LIMITER_PUBLIC_BURST", utils.GetIntEnv("RATE_LIMITER_REQUESTS_BURST", 200)))
		}
		return float64(sec), float64(b)
	}
	sec := a.cfg.PublicRatePerSec
	if sec <= 0 {
		sec = utils.GetIntEnv("RATE_LIMITER_PUBLIC_SEC", utils.GetIntEnv("RATE_LIMITER_REQUESTS_SEC", 100))
	}
	b := a.cfg.PublicBurst
	if b <= 0 {
		b = utils.GetIntEnv("RATE_LIMITER_PUBLIC_BURST", utils.GetIntEnv("RATE_LIMITER_REQUESTS_BURST", 200))
	}
	return float64(sec), float64(b)
}

func extractUserUUIDFromBearer(ctx *gin.Context, authSvc auth.TokenService) string {
	if authSvc == nil {
		return ""
	}
	authHeader := ctx.GetHeader("Authorization")
	if len(authHeader) <= 7 || !strings.EqualFold(authHeader[:7], "Bearer ") {
		return ""
	}
	tokenStr := strings.TrimSpace(authHeader[7:])
	if tokenStr == "" {
		return ""
	}
	_, claims, err := authSvc.ParseToken(tokenStr)
	if err != nil || claims == nil {
		return ""
	}
	if u, ok := claims["user_uuid"].(string); ok && u != "" {
		return u
	}
	if sub, ok := claims["sub"].(string); ok && sub != "" {
		return sub
	}
	return ""
}

func (a *AdaptiveRateLimiter) allowRedis(
	ctx context.Context,
	key string,
	ratePerSec float64,
	capacity float64,
	now time.Time,
) (allowed bool, remaining int64, retryAfterSec int, err error) {
	ttlSec := int(math.Ceil(capacity/math.Max(ratePerSec, 0.1))) + 60
	if ttlSec < 60 {
		ttlSec = 60
	}
	res, err := tokenBucketScript.Run(
		ctx,
		a.cfg.RedisClient,
		[]string{key},
		ratePerSec,
		capacity,
		now.UnixMilli(),
		1,
		ttlSec,
	).Int64Slice()
	if err != nil {
		return false, 0, 0, err
	}
	if len(res) < 3 {
		return false, 0, 0, fmt.Errorf("unexpected token bucket script result length: %d", len(res))
	}
	allowed = res[0] == 1
	remaining = res[1]
	retryAfterSec = int(math.Ceil(float64(res[2]) / 1000.0))
	if !allowed && retryAfterSec < 1 {
		retryAfterSec = 1
	}
	return allowed, remaining, retryAfterSec, nil
}

// Middleware returns a Gin middleware implementing adaptive Redis Token Bucket
// rate limiting with per-IP / per-User bucketing and standard Retry-After headers.
func (a *AdaptiveRateLimiter) Middleware() gin.HandlerFunc {
	cleanupOnce.Do(startCleanupGoroutines)

	return func(ctx *gin.Context) {
		path := ctx.Request.URL.Path
		if path == "/api/v1/healthz" || path == "/healthz" || path == "/metrics" {
			ctx.Next()
			return
		}

		current := a.inFlight.Add(1)
		defer a.inFlight.Add(-1)

		ip := getClientIP(ctx)
		expectedAPIKey := os.Getenv("API_KEY")
		isInternal := false
		if expectedAPIKey != "" {
			apiKey := ctx.GetHeader("X-API-KEY")
			if apiKey == "" {
				apiKey = ctx.GetHeader("x-api-key")
			}
			if apiKey != "" && subtle.ConstantTimeCompare([]byte(apiKey), []byte(expectedAPIKey)) == 1 {
				isInternal = true
			}
		}

		scale, adaptiveLevel := a.adaptiveScale(current)
		if adaptiveLevel != "normal" {
			ctx.Header("X-RateLimit-Adaptive", adaptiveLevel)
		}

		// Hard load-shedding when 1 vCPU host is saturated (internal health/admin traffic exempted).
		if scale == 0 && !isInternal {
			ctx.Header("Retry-After", "1")
			ctx.Header("X-RateLimit-Limit", "0")
			ctx.Header("X-RateLimit-Remaining", "0")
			if a.cfg.Logger != nil && shouldLogRateLimit("adaptive:shed:"+ip) {
				a.cfg.Logger.Warn().
					Int64("in_flight", current).
					Int64("max_in_flight", a.cfg.MaxInFlight).
					Str("client_ip", ip).
					Str("path", path).
					Msg("adaptive load shedding triggered")
			}
			ctx.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":        utils.ErrCodeTooManyRequests,
				"error":       "Server is currently under heavy load. Please retry shortly.",
				"message":     "Too many requests. Please try again later.",
				"retry_after": 1,
			})
			return
		}

		userUUID := extractUserUUIDFromBearer(ctx, a.cfg.AuthService)
		isAuthenticated := userUUID != ""

		// Only apply adaptive scaling to non-internal traffic so load tests and
		// internal service calls are never unexpectedly throttled.
		baseRate, baseBurst := a.resolveRates(isInternal, isAuthenticated)
		effectiveRate := baseRate
		effectiveBurst := baseBurst
		if !isInternal && scale > 0 && scale < 1.0 {
			effectiveRate = math.Max(1, math.Floor(baseRate*scale))
			effectiveBurst = math.Max(1, math.Floor(baseBurst*scale))
		}

		var bucketKey string
		switch {
		case isInternal:
			bucketKey = "rl:tb:internal:" + ip
		case isAuthenticated:
			bucketKey = "rl:tb:user:" + userUUID
		default:
			bucketKey = "rl:tb:ip:" + ip
		}

		now := a.cfg.NowFunc()
		var (
			allowed       bool
			remaining     int64
			retryAfterSec int
		)

		if a.cfg.RedisClient != nil {
			redisCtx, cancel := context.WithTimeout(ctx.Request.Context(), 500*time.Millisecond)
			ok, rem, retry, rErr := a.allowRedis(redisCtx, bucketKey, effectiveRate, effectiveBurst, now)
			cancel()
			if rErr == nil {
				allowed = ok
				remaining = rem
				retryAfterSec = retry
			} else {
				// Fail-open to local in-memory limiter if Redis blips.
				limiter := getRateLimiter(bucketKey, int(effectiveRate), int(effectiveBurst))
				allowed = limiter.Allow()
				if allowed {
					remaining = int64(math.Floor(limiter.Tokens()))
				} else {
					retryAfterSec = 1
				}
			}
		} else {
			limiter := getRateLimiter(bucketKey, int(effectiveRate), int(effectiveBurst))
			allowed = limiter.Allow()
			if allowed {
				remaining = int64(math.Floor(limiter.Tokens()))
			} else {
				retryAfterSec = 1
			}
		}

		if remaining < 0 {
			remaining = 0
		}
		resetAt := now.Add(time.Duration(math.Ceil(effectiveBurst/math.Max(effectiveRate, 1))) * time.Second).Unix()
		ctx.Header("X-RateLimit-Limit", strconv.Itoa(int(effectiveBurst)))
		ctx.Header("X-RateLimit-Remaining", strconv.FormatInt(remaining, 10))
		ctx.Header("X-RateLimit-Reset", strconv.FormatInt(resetAt, 10))

		if !allowed {
			if retryAfterSec < 1 {
				retryAfterSec = 1
			}
			ctx.Header("Retry-After", strconv.Itoa(retryAfterSec))
			if a.cfg.Logger != nil && shouldLogRateLimit(bucketKey) {
				a.cfg.Logger.Warn().
					Str("bucket_key", bucketKey).
					Str("path", path).
					Str("method", ctx.Request.Method).
					Str("client_ip", ip).
					Str("user_uuid", userUUID).
					Str("adaptive_level", adaptiveLevel).
					Int("retry_after_sec", retryAfterSec).
					Msg("adaptive token bucket rate limit exceeded")
			}
			ctx.AbortWithStatusJSON(http.StatusTooManyRequests, gin.H{
				"code":        utils.ErrCodeTooManyRequests,
				"error":       fmt.Sprintf("Rate limit exceeded. Please retry in %d seconds.", retryAfterSec),
				"message":     "Too many requests. Please try again later.",
				"retry_after": retryAfterSec,
			})
			return
		}

		ctx.Next()
	}
}
