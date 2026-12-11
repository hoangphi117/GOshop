package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"goshop/shared/pkg/auth"
	"goshop/shared/pkg/cache"
	"goshop/shared/pkg/utils"

	"github.com/gin-gonic/gin"
)

const (
	defaultIdempotencyLockTTL     = 30 * time.Second
	defaultIdempotencyResponseTTL = 24 * time.Hour
	maxIdempotencyKeyLen          = 128
	maxIdempotencyCachedBodyBytes = 256 * 1024 // 256 KB safety cap
)

// IdempotencyConfig controls the generic Redis-backed Idempotency-Key middleware.
type IdempotencyConfig struct {
	CacheService cache.RedisCacheService
	AuthService  auth.TokenService
	LockTTL      time.Duration
	ResponseTTL  time.Duration
}

type idempotencyLockRecord struct {
	RequestHash string `json:"request_hash"`
	StartedAt   int64  `json:"started_at"`
}

type idempotencyCachedResponse struct {
	RequestHash string `json:"request_hash"`
	StatusCode  int    `json:"status_code"`
	ContentType string `json:"content_type"`
	Body        []byte `json:"body"`
}

type bodyCaptureWriter struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (w *bodyCaptureWriter) Write(b []byte) (int, error) {
	if w.body.Len() < maxIdempotencyCachedBodyBytes {
		remaining := maxIdempotencyCachedBodyBytes - w.body.Len()
		if len(b) <= remaining {
			w.body.Write(b)
		} else {
			w.body.Write(b[:remaining])
		}
	}
	return w.ResponseWriter.Write(b)
}

func (w *bodyCaptureWriter) WriteString(s string) (int, error) {
	if w.body.Len() < maxIdempotencyCachedBodyBytes {
		remaining := maxIdempotencyCachedBodyBytes - w.body.Len()
		if len(s) <= remaining {
			w.body.WriteString(s)
		} else {
			w.body.WriteString(s[:remaining])
		}
	}
	return w.ResponseWriter.WriteString(s)
}

func isIdempotentMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// IdempotencyMiddleware guards mutating HTTP endpoints against double-submit
// using the standard Idempotency-Key (or X-Idempotency-Key) header backed by Redis.
//
// Behaviour:
//   - Requests without an Idempotency-Key header pass through unchanged.
//   - Concurrent duplicate requests with the same key return 409 Conflict.
//   - Reusing the same key with a different request payload returns 422 Unprocessable Entity.
//   - Completed 2xx/4xx responses (excluding 409/429) are replayed with X-Idempotency-Replayed: true.
//   - Transient 5xx errors release the lock without caching so callers can safely retry.
//   - Fails open if Redis is unavailable (downstream DB idempotency still applies).
func IdempotencyMiddleware(cfg IdempotencyConfig) gin.HandlerFunc {
	lockTTL := cfg.LockTTL
	if lockTTL <= 0 {
		lockTTL = defaultIdempotencyLockTTL
	}
	respTTL := cfg.ResponseTTL
	if respTTL <= 0 {
		respTTL = defaultIdempotencyResponseTTL
	}

	return func(ctx *gin.Context) {
		if cfg.CacheService == nil || !isIdempotentMethod(ctx.Request.Method) {
			ctx.Next()
			return
		}

		rawKey := strings.TrimSpace(ctx.GetHeader("Idempotency-Key"))
		if rawKey == "" {
			rawKey = strings.TrimSpace(ctx.GetHeader("X-Idempotency-Key"))
		}
		if rawKey == "" {
			ctx.Next()
			return
		}
		if len(rawKey) > maxIdempotencyKeyLen {
			ctx.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
				"code":  utils.ErrCodeBadRequest,
				"error": fmt.Sprintf("Idempotency-Key must be at most %d characters", maxIdempotencyKeyLen),
			})
			return
		}

		// Read and restore request body to compute deterministic payload fingerprint.
		var bodyBytes []byte
		if ctx.Request.Body != nil {
			readBytes, err := io.ReadAll(io.LimitReader(ctx.Request.Body, maxIdempotencyCachedBodyBytes+1))
			if err != nil {
				ctx.Next()
				return
			}
			_ = ctx.Request.Body.Close()
			ctx.Request.Body = io.NopCloser(bytes.NewBuffer(readBytes))
			bodyBytes = readBytes
		}
		reqHash := sha256Hex(bodyBytes)

		scope := "ip:" + getClientIP(ctx)
		if userUUID := extractUserUUIDFromBearer(ctx, cfg.AuthService); userUUID != "" {
			scope = "user:" + userUUID
		}
		keyDigest := sha256Hex([]byte(rawKey))
		baseKey := fmt.Sprintf("idem:%s:%s:%s:%s", scope, ctx.Request.Method, ctx.Request.URL.Path, keyDigest)
		respKey := baseKey + ":resp"
		lockKey := baseKey + ":lock"

		// 1. Fast path: replay cached response if this key already completed.
		var cached idempotencyCachedResponse
		if err := cfg.CacheService.Get(respKey, &cached); err == nil && cached.StatusCode > 0 {
			if cached.RequestHash != reqHash {
				ctx.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{
					"code":  "IDEMPOTENCY_KEY_PAYLOAD_MISMATCH",
					"error": "Idempotency-Key was already used with a different request payload",
				})
				return
			}
			ctx.Header("X-Idempotency-Replayed", "true")
			contentType := cached.ContentType
			if contentType == "" {
				contentType = "application/json; charset=utf-8"
			}
			ctx.Data(cached.StatusCode, contentType, cached.Body)
			ctx.Abort()
			return
		}

		// 2. Acquire in-flight lock atomically via Redis SETNX.
		lockPayload, _ := json.Marshal(idempotencyLockRecord{
			RequestHash: reqHash,
			StartedAt:   time.Now().Unix(),
		})
		acquired, err := cfg.CacheService.SetNX(lockKey, string(lockPayload), lockTTL)
		if err != nil {
			// Redis unavailable: fail-open so downstream Postgres idempotency handles it.
			ctx.Next()
			return
		}
		if !acquired {
			// Double-check if the first request finished while we contended.
			var completed idempotencyCachedResponse
			if gErr := cfg.CacheService.Get(respKey, &completed); gErr == nil && completed.StatusCode > 0 {
				if completed.RequestHash != reqHash {
					ctx.AbortWithStatusJSON(http.StatusUnprocessableEntity, gin.H{
						"code":  "IDEMPOTENCY_KEY_PAYLOAD_MISMATCH",
						"error": "Idempotency-Key was already used with a different request payload",
					})
					return
				}
				ctx.Header("X-Idempotency-Replayed", "true")
				contentType := completed.ContentType
				if contentType == "" {
					contentType = "application/json; charset=utf-8"
				}
				ctx.Data(completed.StatusCode, contentType, completed.Body)
				ctx.Abort()
				return
			}
			ctx.AbortWithStatusJSON(http.StatusConflict, gin.H{
				"code":  utils.ErrCodeConflict,
				"error": "A request with this Idempotency-Key is already in progress",
			})
			return
		}

		// Ensure the lock is always released when this request completes or panics.
		defer func() {
			_ = cfg.CacheService.Del(lockKey)
		}()

		// 3. Execute downstream handler while capturing status + response body.
		capture := &bodyCaptureWriter{ResponseWriter: ctx.Writer}
		ctx.Writer = capture
		ctx.Next()

		statusCode := capture.Status()
		// Cache deterministic 2xx/4xx outcomes (never cache 5xx, 409, or 429 so callers can retry).
		shouldCache := statusCode >= 200 && statusCode < 500 &&
			statusCode != http.StatusConflict &&
			statusCode != http.StatusTooManyRequests &&
			capture.body.Len() <= maxIdempotencyCachedBodyBytes
		if shouldCache {
			rec := idempotencyCachedResponse{
				RequestHash: reqHash,
				StatusCode:  statusCode,
				ContentType: capture.Header().Get("Content-Type"),
				Body:        append([]byte(nil), capture.body.Bytes()...),
			}
			_ = cfg.CacheService.Set(respKey, rec, respTTL)
		}
	}
}
