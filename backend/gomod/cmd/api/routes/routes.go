package routes

import (
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	otelcodes "go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	_ "goshop/shared/docs"
	"goshop/shared/pkg/auth"
	"goshop/shared/pkg/cache"
	"goshop/shared/pkg/middleware"
	"goshop/shared/pkg/utils"
)

type Route interface {
	Register(r *gin.RouterGroup)
}

type otelProxyTransport struct {
	base http.RoundTripper
}

func (t *otelProxyTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx, span := otel.Tracer("goshop/gateway-proxy").Start(
		req.Context(),
		"gateway.proxy "+req.Method+" "+req.URL.Host,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(
			attribute.String("http.request.method", req.Method),
			attribute.String("server.address", req.URL.Host),
			attribute.String("url.path", req.URL.Path),
		),
	)
	defer span.End()

	outReq := req.Clone(ctx)
	otel.GetTextMapPropagator().Inject(ctx, propagation.HeaderCarrier(outReq.Header))

	resp, err := t.base.RoundTrip(outReq)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(otelcodes.Error, err.Error())
		return nil, err
	}
	span.SetAttributes(attribute.Int("http.response.status_code", resp.StatusCode))
	if resp.StatusCode >= http.StatusInternalServerError {
		span.SetStatus(otelcodes.Error, http.StatusText(resp.StatusCode))
	}
	return resp, nil
}

func newProxyTransport() http.RoundTripper {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableCompression = true
	// Default MaxIdleConnsPerHost is 2, which causes TCP socket churn and
	// TIME_WAIT exhaustion under high-throughput bursts (600-1,500 req/s).
	transport.MaxIdleConns = 512
	transport.MaxIdleConnsPerHost = 128
	transport.IdleConnTimeout = 90 * time.Second
	return &otelProxyTransport{base: transport}
}

func RegisterRoutes(r *gin.Engine, authService auth.TokenService, cacheService cache.RedisCacheService, normalRoutes []Route, adminRoutes []Route) {

	httpLogger := utils.NewLoggerWithPath("api", "http.log", "info")
	recoveryLogger := utils.NewLoggerWithPath("api", "recovery.log", "warning")
	rateLimiterLogger := utils.NewLoggerWithPath("api", "rate_limiter.log", "warning")

	adaptiveLimiter := middleware.NewAdaptiveRateLimiter(middleware.AdaptiveRateLimitConfig{
		AuthService: authService,
		Logger:      rateLimiterLogger,
	}, cacheService)

	r.Use(gzip.Gzip(gzip.DefaultCompression))
	r.Use(
		adaptiveLimiter.Middleware(),
		middleware.CORSMiddleware(),
		middleware.TraceMiddleware(),
		middleware.LoggerMiddleware(httpLogger),
		middleware.RecoveryMiddleware(recoveryLogger),
		middleware.IdempotencyMiddleware(middleware.IdempotencyConfig{
			CacheService: cacheService,
			AuthService:  authService,
		}),
	)

	middleware.InitAuthMiddleware(authService, cacheService)

	// Swagger documentation route
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	r.GET("/swagger", func(ctx *gin.Context) {
		ctx.Redirect(301, "/swagger/index.html")
	})

	// JWKS (JSON Web Key Set) endpoint for offline JWT verification across microservices
	jwksHandler := func(ctx *gin.Context) {
		ctx.Header("Cache-Control", "public, max-age=3600")
		ctx.JSON(http.StatusOK, authService.GetJWKS())
	}
	r.GET("/.well-known/jwks.json", jwksHandler)

	v1api := r.Group("/api/v1")
	v1api.GET("/.well-known/jwks.json", jwksHandler)

	sharedProxyTransport := newProxyTransport()

	// API Gateway reverse proxy for Identity microservice endpoints
	identityURL := utils.GetEnv("IDENTITY_SERVICE_URL", "http://localhost:8081")
	if parsedIdentityURL, err := url.Parse(identityURL); err == nil && parsedIdentityURL.Scheme != "" {
		identityProxy := httputil.NewSingleHostReverseProxy(parsedIdentityURL)
		identityProxy.Transport = sharedProxyTransport

		identityProxy.ModifyResponse = func(resp *http.Response) error {
			// Strip upstream CORS headers to prevent duplicate values when combined with Gateway CORS middleware
			resp.Header.Del("Access-Control-Allow-Origin")
			resp.Header.Del("Access-Control-Allow-Credentials")
			resp.Header.Del("Access-Control-Allow-Methods")
			resp.Header.Del("Access-Control-Allow-Headers")
			resp.Header.Del("Access-Control-Max-Age")
			return nil
		}
		identityProxyHandler := func(ctx *gin.Context) {
			ctx.Request.Host = parsedIdentityURL.Host
			// Strip Accept-Encoding to prevent upstream double gzip compression
			ctx.Request.Header.Del("Accept-Encoding")
			identityProxy.ServeHTTP(ctx.Writer, ctx.Request)
		}

		v1api.Any("/auth", identityProxyHandler)
		v1api.Any("/auth/*any", identityProxyHandler)
		v1api.Any("/users", identityProxyHandler)
		v1api.Any("/users/*any", identityProxyHandler)
		v1api.Any("/addresses", identityProxyHandler)
		v1api.Any("/addresses/*any", identityProxyHandler)
		v1api.Any("/admin/users", identityProxyHandler)
		v1api.Any("/admin/users/*any", identityProxyHandler)
	}

	// API Gateway reverse proxy for Notification microservice endpoints
	notificationURL := utils.GetEnv("NOTIFICATION_SERVICE_URL", "http://localhost:8082")
	if parsedNotifURL, err := url.Parse(notificationURL); err == nil && parsedNotifURL.Scheme != "" {
		notifProxy := httputil.NewSingleHostReverseProxy(parsedNotifURL)
		notifProxy.Transport = sharedProxyTransport

		notifProxy.ModifyResponse = func(resp *http.Response) error {
			resp.Header.Del("Access-Control-Allow-Origin")
			resp.Header.Del("Access-Control-Allow-Credentials")
			resp.Header.Del("Access-Control-Allow-Methods")
			resp.Header.Del("Access-Control-Allow-Headers")
			resp.Header.Del("Access-Control-Max-Age")
			return nil
		}
		notifProxyHandler := func(ctx *gin.Context) {
			ctx.Request.Host = parsedNotifURL.Host
			ctx.Request.Header.Del("Accept-Encoding")
			notifProxy.ServeHTTP(ctx.Writer, ctx.Request)
		}

		v1api.Any("/notifications", notifProxyHandler)
		v1api.Any("/notifications/*any", notifProxyHandler)
		v1api.Any("/admin/notifications", notifProxyHandler)
		v1api.Any("/admin/notifications/*any", notifProxyHandler)
	}

	// API Gateway reverse proxy for Payment microservice endpoints
	paymentURL := utils.GetEnv("PAYMENT_SERVICE_URL", "http://localhost:8083")
	if parsedPaymentURL, err := url.Parse(paymentURL); err == nil && parsedPaymentURL.Scheme != "" {
		paymentProxy := httputil.NewSingleHostReverseProxy(parsedPaymentURL)
		paymentProxy.Transport = sharedProxyTransport

		paymentProxy.ModifyResponse = func(resp *http.Response) error {
			resp.Header.Del("Access-Control-Allow-Origin")
			resp.Header.Del("Access-Control-Allow-Credentials")
			resp.Header.Del("Access-Control-Allow-Methods")
			resp.Header.Del("Access-Control-Allow-Headers")
			resp.Header.Del("Access-Control-Max-Age")
			return nil
		}
		paymentProxyHandler := func(ctx *gin.Context) {
			ctx.Request.Host = parsedPaymentURL.Host
			ctx.Request.Header.Del("Accept-Encoding")
			paymentProxy.ServeHTTP(ctx.Writer, ctx.Request)
		}

		v1api.Any("/payments", paymentProxyHandler)
		v1api.Any("/payments/*any", paymentProxyHandler)
		v1api.Any("/admin/payments", paymentProxyHandler)
		v1api.Any("/admin/payments/*any", paymentProxyHandler)
		v1api.Any("/webhooks/payment", paymentProxyHandler)
		v1api.Any("/webhooks/payment/*any", paymentProxyHandler)
	}

	// API Gateway reverse proxy for Coupon microservice endpoints
	couponURL := utils.GetEnv("COUPON_SERVICE_URL", "")
	if couponURL != "" {
		if parsedCouponURL, err := url.Parse(couponURL); err == nil && parsedCouponURL.Scheme != "" {
			couponProxy := httputil.NewSingleHostReverseProxy(parsedCouponURL)
			couponProxy.Transport = sharedProxyTransport

			couponProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			couponProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedCouponURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				couponProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/coupons", couponProxyHandler)
			v1api.Any("/coupons/*any", couponProxyHandler)
			v1api.Any("/admin/coupons", couponProxyHandler)
			v1api.Any("/admin/coupons/*any", couponProxyHandler)
		}
	}

	// API Gateway reverse proxy for Inventory microservice endpoints
	inventoryURL := utils.GetEnv("INVENTORY_SERVICE_URL", "")
	if inventoryURL != "" {
		if parsedInventoryURL, err := url.Parse(inventoryURL); err == nil && parsedInventoryURL.Scheme != "" {
			inventoryProxy := httputil.NewSingleHostReverseProxy(parsedInventoryURL)
			inventoryProxy.Transport = sharedProxyTransport

			inventoryProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			inventoryProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedInventoryURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				inventoryProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/admin/inventory", inventoryProxyHandler)
			v1api.Any("/admin/inventory/*any", inventoryProxyHandler)
			v1api.Any("/inventory", inventoryProxyHandler)
			v1api.Any("/inventory/*any", inventoryProxyHandler)
		}
	}

	// API Gateway reverse proxy for Catalog microservice endpoints
	catalogURL := utils.GetEnv("CATALOG_SERVICE_URL", "http://localhost:8086")
	isCatalogProxied := false
	var catalogProxyHandler gin.HandlerFunc
	if catalogURL != "" {
		if parsedCatalogURL, err := url.Parse(catalogURL); err == nil && parsedCatalogURL.Scheme != "" {
			catalogProxy := httputil.NewSingleHostReverseProxy(parsedCatalogURL)
			catalogProxy.Transport = sharedProxyTransport

			catalogProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			catalogProxyHandler = func(ctx *gin.Context) {
				ctx.Request.Host = parsedCatalogURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				// /products/suggest is a fixed-rate internal read used by the
				// recommendations service. That service has no API key of its
				// own, and requiring one would quietly reduce hybrid search to
				// its keyword half. The edge (nginx or this gateway) is where
				// the key belongs, so it is injected here; /products/search, the
				// public path, is deliberately not included.
				if ctx.Request.URL.Path == "/products/suggest" || ctx.Request.URL.Path == "/api/v1/products/suggest" {
					if key := os.Getenv("API_KEY"); key != "" {
						ctx.Request.Header.Set("X-API-KEY", key)
					}
				}
				catalogProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			// Proxy categories through the gateway. Admin product and category
			// paths are registered on the `admin` group below, not here: this
			// group carries no middleware, and a proxy registered on it would
			// forward writes to catalog without ever checking the JWT. That is
			// the hole the previous edge routing had, and it let an anonymous
			// caller create and read products.
			v1api.Any("/categories", catalogProxyHandler)
			v1api.Any("/categories/*any", catalogProxyHandler)
			v1api.Any("/flash-sales", catalogProxyHandler)
			v1api.Any("/flash-sales/*any", catalogProxyHandler)
			// Public /products is routed in NoRoute so the catalog proxy can fall through
			// to the review service for /products/{uuid}/reviews*.
			isCatalogProxied = true
		}
	}

	// API Gateway reverse proxy for Cart microservice endpoints
	cartURL := utils.GetEnv("CART_SERVICE_URL", "")
	if cartURL != "" {
		if parsedCartURL, err := url.Parse(cartURL); err == nil && parsedCartURL.Scheme != "" {
			cartProxy := httputil.NewSingleHostReverseProxy(parsedCartURL)
			cartProxy.Transport = sharedProxyTransport

			cartProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			cartProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedCartURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				cartProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/cart", cartProxyHandler)
			v1api.Any("/cart/*any", cartProxyHandler)
		}
	}

	// API Gateway reverse proxy for Banner microservice endpoints.
	// Dual-run: when BANNER_SERVICE_URL is unset, the in-monolith banner module
	// keeps serving /banners and /admin/banners (registered further below).
	bannerURL := utils.GetEnv("BANNER_SERVICE_URL", "")
	if bannerURL != "" {
		if parsedBannerURL, err := url.Parse(bannerURL); err == nil && parsedBannerURL.Scheme != "" {
			bannerProxy := httputil.NewSingleHostReverseProxy(parsedBannerURL)
			bannerProxy.Transport = sharedProxyTransport

			bannerProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			bannerProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedBannerURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				bannerProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/banners", bannerProxyHandler)
			v1api.Any("/admin/banners", bannerProxyHandler)
			v1api.Any("/admin/banners/*any", bannerProxyHandler)
		}
	}

	// API Gateway reverse proxy for Recommendations microservice endpoints.
	// Unset keeps the route absent rather than inventing an empty shelf.
	// The handler outlives this block because NoRoute also dispatches to it.
	var recsProxyHandler gin.HandlerFunc
	recsURL := utils.GetEnv("RECOMMENDATIONS_SERVICE_URL", "")
	if recsURL != "" {
		if parsedRecsURL, err := url.Parse(recsURL); err == nil && parsedRecsURL.Scheme != "" {
			recsProxy := httputil.NewSingleHostReverseProxy(parsedRecsURL)
			recsProxy.Transport = sharedProxyTransport

			recsProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			recsProxyHandler = func(ctx *gin.Context) {
				ctx.Request.Host = parsedRecsURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				recsProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.GET("/recommendations", recsProxyHandler)
			v1api.GET("/recommendations/personalized", recsProxyHandler)
			// Similar products belong to the product namespace on the
			// storefront but are served by this service: catalog cannot rank
			// by embedding distance without owning the vectors.
			v1api.GET("/products/similar", recsProxyHandler)
			// Hybrid search supersedes the catalog's keyword-only listing: it
			// fuses Meilisearch's ranking with pgvector's, and only this service
			// has the second half.
			v1api.GET("/products/search", recsProxyHandler)
		}
	}

	// API Gateway reverse proxy for Order microservice endpoints
	orderURL := utils.GetEnv("ORDER_SERVICE_URL", "")
	if orderURL != "" {
		if parsedOrderURL, err := url.Parse(orderURL); err == nil && parsedOrderURL.Scheme != "" {
			orderProxy := httputil.NewSingleHostReverseProxy(parsedOrderURL)
			orderProxy.Transport = sharedProxyTransport

			orderProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			orderProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedOrderURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				orderProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/orders", orderProxyHandler)
			v1api.Any("/orders/*any", orderProxyHandler)
			v1api.Any("/admin/orders", orderProxyHandler)
			v1api.Any("/admin/orders/*any", orderProxyHandler)
			v1api.Any("/admin/returns", orderProxyHandler)
			v1api.Any("/admin/returns/*any", orderProxyHandler)
			v1api.Any("/shipping", orderProxyHandler)
			v1api.Any("/shipping/*any", orderProxyHandler)
		}
	}

	// API Gateway reverse proxy for Review microservice endpoints. The monolith
	// no longer serves reviews: with REVIEW_SERVICE_URL unset these paths 404.
	reviewURL := utils.GetEnv("REVIEW_SERVICE_URL", "")
	isReviewProxied := false
	var reviewProxyHandler func(ctx *gin.Context)
	if reviewURL != "" {
		if parsedReviewURL, err := url.Parse(reviewURL); err == nil && parsedReviewURL.Scheme != "" {
			reviewProxy := httputil.NewSingleHostReverseProxy(parsedReviewURL)
			reviewProxy.Transport = sharedProxyTransport

			reviewProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			reviewProxyHandler = func(ctx *gin.Context) {
				ctx.Request.Host = parsedReviewURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				reviewProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/reviews", reviewProxyHandler)
			v1api.Any("/reviews/*any", reviewProxyHandler)
			v1api.Any("/admin/reviews", reviewProxyHandler)
			v1api.Any("/admin/reviews/*any", reviewProxyHandler)
			// /products/{uuid}/reviews* also lands here; catalog handles the rest via NoRoute.
			isReviewProxied = true
		}
	}

	// API Gateway reverse proxy for Analytics microservice endpoints. Analytics
	// owns its reporting DB and projection consumer now: with
	// ANALYTICS_SERVICE_URL unset these paths 404.
	analyticsURL := utils.GetEnv("ANALYTICS_SERVICE_URL", "")
	if analyticsURL != "" {
		if parsedAnalyticsURL, err := url.Parse(analyticsURL); err == nil && parsedAnalyticsURL.Scheme != "" {
			analyticsProxy := httputil.NewSingleHostReverseProxy(parsedAnalyticsURL)
			analyticsProxy.Transport = sharedProxyTransport

			analyticsProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			analyticsProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedAnalyticsURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				analyticsProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/admin/analytics", analyticsProxyHandler)
			v1api.Any("/admin/analytics/*any", analyticsProxyHandler)

			// Public interaction telemetry + the search-history read model the
			// storefront dropdown reads. Identity travels as the anon cookie or
			// the bearer token; the proxy must not strip Cookie, so nothing is
			// rewritten here beyond the upstream host.
			v1api.POST("/events", analyticsProxyHandler)
			v1api.GET("/search/history", analyticsProxyHandler)
			v1api.DELETE("/search/history", analyticsProxyHandler)
		}
	}

	// API Gateway reverse proxy for Chat microservice endpoints. Chat moved to
	// its own service and database: with CHAT_SERVICE_URL unset these paths 404.
	chatURL := utils.GetEnv("CHAT_SERVICE_URL", "")
	if chatURL != "" {
		if parsedChatURL, err := url.Parse(chatURL); err == nil && parsedChatURL.Scheme != "" {
			chatProxy := httputil.NewSingleHostReverseProxy(parsedChatURL)
			chatProxy.Transport = sharedProxyTransport

			chatProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			chatProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedChatURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				chatProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/chat", chatProxyHandler)
			v1api.Any("/chat/*any", chatProxyHandler)
			v1api.Any("/admin/chat", chatProxyHandler)
			v1api.Any("/admin/chat/*any", chatProxyHandler)
		}
	}

	// API Gateway reverse proxy for Media microservice endpoints. Upload moved
	// to its own stateless service: with MEDIA_SERVICE_URL unset and the
	// UploadModule still wired, these paths would double-register, so the
	// legacy module must be removed from app.go at the same time.
	mediaURL := utils.GetEnv("MEDIA_SERVICE_URL", "")
	if mediaURL != "" {
		if parsedMediaURL, err := url.Parse(mediaURL); err == nil && parsedMediaURL.Scheme != "" {
			mediaProxy := httputil.NewSingleHostReverseProxy(parsedMediaURL)
			mediaProxy.Transport = sharedProxyTransport

			mediaProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				return nil
			}
			mediaProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedMediaURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				mediaProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			// /upload/presign and /upload/confirm are proxied to the media service.
			v1api.Any("/upload/*any", mediaProxyHandler)
		}
	}

	// API Gateway reverse proxy for the AI shopping assistant. With
	// ASSISTANT_SERVICE_URL unset these paths 404, which is what `make dev`
	// hit: the assistant ran in its own container but no gateway forwarded
	// to it. FlushInterval -1 disables response buffering so the SSE stream
	// delivers deltas as they are produced instead of all at once at the end.
	assistantURL := utils.GetEnv("ASSISTANT_SERVICE_URL", "")
	if assistantURL != "" {
		if parsedAssistantURL, err := url.Parse(assistantURL); err == nil && parsedAssistantURL.Scheme != "" {
			assistantProxy := httputil.NewSingleHostReverseProxy(parsedAssistantURL)
			assistantProxy.Transport = sharedProxyTransport
			assistantProxy.FlushInterval = -1

			assistantProxy.ModifyResponse = func(resp *http.Response) error {
				resp.Header.Del("Access-Control-Allow-Origin")
				resp.Header.Del("Access-Control-Allow-Credentials")
				resp.Header.Del("Access-Control-Allow-Methods")
				resp.Header.Del("Access-Control-Allow-Headers")
				resp.Header.Del("Access-Control-Max-Age")
				// The gzip middleware wraps the response after this proxy has
				// copied the upstream Content-Length. That length describes the
				// uncompressed body, so leaving it set sends the browser a
				// compressed body with a plain one's length and Chrome aborts
				// with ERR_CONTENT_LENGTH_MISMATCH. Let net/http compute it
				// from the bytes actually written.
				resp.Header.Del("Content-Length")
				return nil
			}
			assistantProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedAssistantURL.Host
				ctx.Request.Header.Del("Accept-Encoding")
				assistantProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}

			v1api.Any("/assistant", assistantProxyHandler)
			v1api.Any("/assistant/*any", assistantProxyHandler)
		}
	}

	// Reverse proxy for the WebSocket endpoint. The ws upgrade moved to the
	// ws-gateway binary: with WS_GATEWAY_URL unset these paths 404. httputil	// handles the 101 Switching Protocols upgrade; ws-gateway authenticates
	// via the ?token= query param itself, so no auth middleware here (same
	// trust boundary as nginx routing /api/v1/ws straight to ws-gateway).
	wsURL := utils.GetEnv("WS_GATEWAY_URL", "")
	if wsURL != "" {
		if parsedWSURL, err := url.Parse(wsURL); err == nil && parsedWSURL.Scheme != "" {
			wsProxy := httputil.NewSingleHostReverseProxy(parsedWSURL)
			wsProxyHandler := func(ctx *gin.Context) {
				ctx.Request.Host = parsedWSURL.Host
				wsProxy.ServeHTTP(ctx.Writer, ctx.Request)
			}
			v1api.GET("/ws", wsProxyHandler)
		}
	}

	public := v1api.Group("")

	protected := v1api.Group("")
	protected.Use(middleware.ApiKeyMiddleware(), middleware.AuthMiddleware())

	admin := v1api.Group("/admin")
	admin.Use(middleware.ApiKeyMiddleware(), middleware.AuthMiddleware())
	admin.Use(middleware.RequireRole(middleware.RoleAdmin, middleware.RoleModerator))

	// Admin catalog writes, behind the same three checks as every other admin
	// route. Registered here rather than next to the public catalog proxy so
	// the middleware actually applies: Gin resolves a route to the group it
	// was declared on, so an unauthenticated registration would win.
	if catalogProxyHandler != nil {
		admin.Any("/products", catalogProxyHandler)
		admin.Any("/products/*any", catalogProxyHandler)
		admin.Any("/categories", catalogProxyHandler)
		admin.Any("/categories/*any", catalogProxyHandler)
		admin.Any("/flash-sales", catalogProxyHandler)
		admin.Any("/flash-sales/*any", catalogProxyHandler)
	}

	// PublicRegistrar marks routes that must skip auth (health checks polled by
	// uptime monitors and load balancers).
	type PublicRegistrar interface{ RegisterPublic(r *gin.RouterGroup) }
	for _, route := range normalRoutes {
		if pr, ok := route.(PublicRegistrar); ok {
			pr.RegisterPublic(public)
		} else {
			route.Register(protected)
		}
	}

	for _, route := range adminRoutes {
		route.Register(admin)
	}

	r.NoRoute(func(ctx *gin.Context) {
		p := ctx.Request.URL.Path

		// Similar products are served by the recommendations service, but live
		// in the catalog's namespace. The catalog NoRoute below matches every
		// /products/* and would swallow this path before it is ever seen.
		if recsProxyHandler != nil &&
			((p == "/api/v1/products/similar") || (p == "/products/similar") ||
				(p == "/api/v1/products/search") || (p == "/products/search")) {
			if !strings.HasPrefix(p, "/api/v1") {
				ctx.Request.URL.Path = "/api/v1" + p
			}
			recsProxyHandler(ctx)
			return
		}

		// Product review endpoints belong to the review service; everything else
		// under /products goes to catalog.
		if isReviewProxied && reviewProxyHandler != nil &&
			(strings.HasPrefix(p, "/api/v1/products/") || strings.HasPrefix(p, "/products/")) &&
			strings.Contains(p, "/reviews") {
			if !strings.HasPrefix(p, "/api/v1") {
				ctx.Request.URL.Path = "/api/v1" + p
			}
			reviewProxyHandler(ctx)
			return
		}

		if isCatalogProxied && catalogProxyHandler != nil && (strings.HasPrefix(p, "/api/v1/products") || strings.HasPrefix(p, "/products")) {
			if !strings.HasPrefix(p, "/api/v1") {
				ctx.Request.URL.Path = "/api/v1" + p
			}
			catalogProxyHandler(ctx)
			return
		}

		if !strings.HasPrefix(p, "/api/v1") && !strings.HasPrefix(p, "/internal") && !strings.HasPrefix(p, "/swagger") && !strings.HasPrefix(p, "/.well-known") {
			ctx.Request.URL.Path = "/api/v1" + p
			r.HandleContext(ctx)
			return
		}
		ctx.JSON(404, gin.H{
			"error": "Not found",
			"path":  ctx.Request.URL.Path,
		})
	})
}
