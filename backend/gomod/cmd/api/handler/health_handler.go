package handler

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog"

	"goshop/shared/pkg/discord"
	"goshop/shared/pkg/kafka"
	"goshop/shared/pkg/messaging"
	"goshop/shared/pkg/storage"
	"goshop/shared/pkg/utils"
)

var appStartTime = time.Now()

// Pinger is the dependency HealthHandler needs from a database pool.
type Pinger interface {
	Ping(ctx context.Context) error
}

type HealthHandler struct {
	// dbPool is the database dependency of this service. It is accepted as a
	// minimal interface so any service binary (owning its own pool) can plug
	// its connectivity check in.
	dbPool          Pinger
	redisClient     *redis.Client
	broker          messaging.Broker
	storageService  storage.StorageService
	discordNotifier discord.Notifier
	logger          *zerolog.Logger
	// skip are dependency names excluded from the verdict and the response.
	// A deployment can legitimately run without a shared cache (the cache layer
	// falls back to process memory) and /healthz must not 503 forever over it,
	// or the platform restarts a container that is serving fine.
	skip map[string]bool
}

// lagReporter is the optional Kafka lag surface (R3). The concrete kafka
// adapter implements LagInfo; other Broker impls (mocks, tests) do not,
// so probe it with a type assertion, never a hard interface requirement.
type lagReporter interface {
	LagInfo() map[string]int64
}

func NewHealthHandler(
	dbPool Pinger,
	redisClient *redis.Client,
	broker messaging.Broker,
	storageService storage.StorageService,
	discordNotifier discord.Notifier,
	logger *zerolog.Logger,
) *HealthHandler {
	return &HealthHandler{
		dbPool:          dbPool,
		redisClient:     redisClient,
		broker:          broker,
		storageService:  storageService,
		discordNotifier: discordNotifier,
		logger:          logger,
		skip:            parseSkipList(utils.GetEnv("HEALTH_SKIP", "")),
	}
}

// parseSkipList turns HEALTH_SKIP ("redis,storage") into a lookup set.
func parseSkipList(raw string) map[string]bool {
	out := make(map[string]bool)
	for _, part := range strings.Split(raw, ",") {
		if name := strings.ToLower(strings.TrimSpace(part)); name != "" {
			out[name] = true
		}
	}
	return out
}

// HealthCheck godoc
// @Summary      Comprehensive System Healthcheck
// @Description  Validates connectivity of Database, Redis, Kafka, and Object Storage. Sends Discord alerts on degradation.
// @Tags         Health
// @Produce      json
// @Success      200 {object} map[string]any
// @Failure      503 {object} map[string]any
// @Router       /healthz [get]
func (h *HealthHandler) HealthCheck(c *gin.Context) {
	h.checkDependencies(c, true)
}

func (h *HealthHandler) checkDependencies(c *gin.Context, alertOnFailure bool) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 4*time.Second)
	defer cancel()

	services := make(map[string]string)
	isHealthy := true
	var errorDetails []string

	// 1. Check PostgreSQL Database Pool
	if h.skip["database"] {
		services["database"] = "skipped"
	} else if h.dbPool != nil {
		if err := h.dbPool.Ping(ctx); err != nil {
			services["database"] = "down"
			isHealthy = false
			errorDetails = append(errorDetails, fmt.Sprintf("PostgreSQL: %v", err))
		} else {
			services["database"] = "up"
		}
	} else {
		services["database"] = "unconfigured"
	}

	// 2. Check Redis Cache & PubSub
	if h.skip["redis"] {
		services["redis"] = "skipped"
	} else if h.redisClient != nil {
		if err := h.redisClient.Ping(ctx).Err(); err != nil {
			services["redis"] = "down"
			isHealthy = false
			errorDetails = append(errorDetails, fmt.Sprintf("Redis: %v", err))
		} else {
			services["redis"] = "up"
		}
	} else {
		services["redis"] = "unconfigured"
	}

	// 3. Check Kafka messaging broker.
	if h.skip["messaging"] {
		services["messaging"] = "skipped"
	} else if h.broker != nil {
		if !h.broker.IsHealthy() {
			services["messaging"] = "down"
			isHealthy = false
			errorDetails = append(errorDetails, "Messaging: connection closed")
		} else {
			services["messaging"] = "up"
		}
	} else {
		services["messaging"] = "unconfigured"
	}

	// 4. Check Storage Provider (S3 / Cloudflare R2 / MinIO / Local)
	if h.skip["storage"] {
		services["storage"] = "skipped"
	} else if h.storageService != nil {
		// Give Storage its own bounded context so a slow broker check (8s dial
		// timeout) cannot expire the shared ctx before Storage is probed.
		storageCtx, storageCancel := context.WithTimeout(c.Request.Context(), 4*time.Second)
		defer storageCancel()
		if !h.storageService.IsHealthy(storageCtx) {
			services["storage"] = "down"
			isHealthy = false
			errorDetails = append(errorDetails, "Storage: healthcheck failed")
		} else {
			services["storage"] = "up"
		}
	} else {
		services["storage"] = "unconfigured"
	}

	uptime := time.Since(appStartTime).Round(time.Second).String()

	response := gin.H{
		"status":         "healthy",
		"timestamp":      time.Now().UTC().Format(time.RFC3339),
		"uptime":         uptime,
		"uptime_seconds": int64(time.Since(appStartTime).Seconds()),
		"services":       services,
	}
	// R3: consumer-group lag from the Kafka adapter, when available.
	// Phase 1: lag above threshold degrades the check so alerts fire.
	// Threshold lives in the kafka package so services cannot drift apart.
	if h.broker != nil {
		if lagger, ok := h.broker.(lagReporter); ok {
			if lag := lagger.LagInfo(); len(lag) > 0 {
				response["messaging_lag"] = lag
				for group, n := range lag {
					if n > kafka.LagAlertThreshold {
						isHealthy = false
						errorDetails = append(errorDetails, fmt.Sprintf("Kafka lag %s=%d exceeds %d", group, n, kafka.LagAlertThreshold))
					}
				}
			}
		}
	}

	if !isHealthy {
		response["status"] = "degraded"

		// Send alert to Discord asynchronously
		if alertOnFailure && h.discordNotifier != nil {
			go func() {
				detailMsg := ""
				if len(errorDetails) > 0 {
					detailMsg = fmt.Sprintf("Errors: %v", errorDetails)
				}
				_ = h.discordNotifier.SendHealthStatus(context.Background(), false, services, detailMsg)
			}()
		}

		if h.logger != nil {
			h.logger.Warn().
				Str("trace_id", c.GetString("trace_id")).
				Interface("services", services).
				Strs("errors", errorDetails).
				Msg("Health check degraded")
		}
		c.JSON(http.StatusServiceUnavailable, response)
		return
	}

	if h.logger != nil {
		h.logger.Info().
			Str("trace_id", c.GetString("trace_id")).
			Interface("services", services).
			Msg("Health check passed")
	}
	c.JSON(http.StatusOK, response)
}

// LivenessCheck godoc (Kubernetes / Docker Liveness Probe)
func (h *HealthHandler) LivenessCheck(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "alive",
		"uptime": time.Since(appStartTime).Round(time.Second).String(),
	})
}

// ReadinessCheck godoc (Kubernetes / Load Balancer Readiness Probe)
func (h *HealthHandler) ReadinessCheck(c *gin.Context) {
	h.checkDependencies(c, false)
}

// TestDiscordAlert godoc
// @Summary      Test Discord Webhook Alerting
// @Description  Manually triggers a test alert to verify Discord Webhook configuration
// @Tags         Health
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Produce      json
// @Success      200 {object} utils.APIResponse{data=map[string]any}
// @Router       /admin/health/test-discord [post]
func (h *HealthHandler) TestDiscordAlert(c *gin.Context) {
	if h.discordNotifier == nil {
		utils.ResponseError(c, utils.NewError(utils.ErrCodeBadRequest, "Discord notifier is not configured"))
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 5*time.Second)
	defer cancel()

	fields := map[string]string{
		"Triggered By": c.GetString("user_email"),
		"Environment":  utils.GetEnv("APP_ENV", "development"),
		"Timestamp":    time.Now().UTC().Format(time.RFC3339),
	}

	err := h.discordNotifier.SendAlert(ctx, "Test Discord Notification", "This is a verification test from GOshop Health Monitoring System.", discord.SeverityInfo, fields)
	if err != nil {
		utils.ResponseError(c, utils.NewError(utils.ErrCodeInternal, "Failed to send discord alert: "+err.Error()))
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Discord test alert sent successfully", gin.H{
		"sent": true,
		"time": time.Now().UTC().Format(time.RFC3339),
	})
}
