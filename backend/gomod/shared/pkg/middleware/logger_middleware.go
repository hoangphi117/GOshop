package middleware

import (
	"bytes"
	"encoding/json"
	"fmt"
	"goshop/shared/pkg/logger"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/rs/zerolog"
)

type CustomResponseWriter struct {
	gin.ResponseWriter
	body *bytes.Buffer
}

func (w *CustomResponseWriter) Write(data []byte) (n int, err error) {
	w.body.Write(data)
	return w.ResponseWriter.Write(data)
}

func LoggerMiddleware(httpLogger *zerolog.Logger) gin.HandlerFunc {
	// In production, skip buffering and JSON-unmarshaling request/response bodies
	// on every request: copying 50-100 KB product list payloads into bytes.Buffer
	// and unmarshaling them burns CPU/GC under load. Set LOG_HTTP_BODIES=true to
	// opt back into verbose body logging when debugging.
	captureBodies := !strings.EqualFold(os.Getenv("APP_ENV"), "production") ||
		strings.EqualFold(os.Getenv("LOG_HTTP_BODIES"), "true")

	return func(ctx *gin.Context) {
		start := time.Now()
		if !captureBodies {
			ctx.Next()

			duration := time.Since(start)
			statusCode := ctx.Writer.Status()

			logEvent := httpLogger.Info()
			if statusCode >= 500 {
				logEvent = httpLogger.Error()
			} else if statusCode >= 400 {
				logEvent = httpLogger.Warn()
			}

			logEvent.
				Str("trace_id", logger.GetTraceId(ctx.Request.Context())).
				Str("method", ctx.Request.Method).
				Str("path", ctx.Request.URL.Path).
				Str("query", ctx.Request.URL.RawQuery).
				Str("ip", ctx.ClientIP()).
				Str("user_agent", ctx.Request.UserAgent()).
				Str("host", ctx.Request.Host).
				Int64("content_length", ctx.Request.ContentLength).
				Int("response_bytes", ctx.Writer.Size()).
				Int("status_code", statusCode).
				Int64("duration_ms", duration.Milliseconds()).
				Msg("HTTP Request Log")
			return
		}

		contentType := ctx.GetHeader("Content-Type")
		requestBody := make(map[string]any)
		var formFiles []map[string]any
		var sensitiveFields = []string{
			"password", "pass", "new_password", "confirm_password", "newPassword", "confirmPassword",
		}

		if strings.HasPrefix(contentType, "multipart/form-data") {
			bodyBytes, err := io.ReadAll(ctx.Request.Body)
			if err != nil {
				httpLogger.Error().Err(err).Msg("Failed to read multipart request body")
			}
			ctx.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))

			if err := ctx.Request.ParseMultipartForm(32 << 20); err == nil && ctx.Request.MultipartForm != nil {
				for key, vals := range ctx.Request.MultipartForm.Value {
					if len(vals) == 1 {
						requestBody[key] = vals[0]
					} else {
						requestBody[key] = vals
					}
				}

				for field, files := range ctx.Request.MultipartForm.File {
					for _, f := range files {
						formFiles = append(formFiles, map[string]any{
							"field":        field,
							"filename":     f.Filename,
							"size":         formatFileSize(f.Size),
							"content-type": f.Header.Get("Content-Type"),
						})
					}
				}

				if len(formFiles) > 0 {
					requestBody["form_files"] = formFiles
				}
			}

			// Restore request body for downstream handlers and reverse proxy
			ctx.Request.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			ctx.Request.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(bodyBytes)), nil
			}
		} else {
			bodyBytes, err := io.ReadAll(ctx.Request.Body) // 1. Lay du lieu trong body ra doc het => body empty
			if err != nil {
				httpLogger.Error().Err(err).Msg("Failed to read request body")
			}

			ctx.Request.Body = io.NopCloser(bytes.NewBuffer(bodyBytes)) // 2. Nap lai du lieu cho body
			ctx.Request.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(bodyBytes)), nil
			}

			if strings.HasPrefix(contentType, "application/json") {
				_ = json.Unmarshal(bodyBytes, &requestBody)
			} else {
				values, _ := url.ParseQuery(string(bodyBytes))
				for key, vals := range values {
					if len(vals) == 1 {
						requestBody[key] = vals[0]
					} else {
						requestBody[key] = vals
					}
				}
			}
		}

		customWriter := &CustomResponseWriter{
			ResponseWriter: ctx.Writer,
			body:           bytes.NewBufferString(""),
		}

		ctx.Writer = customWriter

		ctx.Next()

		duration := time.Since(start)

		statusCode := ctx.Writer.Status()

		responseContentType := ctx.Writer.Header().Get("Content-Type")
		responseBodyRaw := customWriter.body.String()
		var responseBodyParsed interface{}
		if strings.HasPrefix(responseContentType, "image/") {
			responseBodyParsed = "[BINARY DATA]"
		} else if strings.HasPrefix(responseContentType, "application/json") ||
			strings.HasPrefix(strings.TrimSpace(responseBodyRaw), "{") ||
			strings.HasPrefix(strings.TrimSpace(responseBodyRaw), "[") {
			if err := json.Unmarshal([]byte(responseBodyRaw), &responseBodyParsed); err != nil {
				responseBodyParsed = responseBodyRaw
			}
		} else {
			responseBodyParsed = responseBodyRaw
		}

		logEvent := httpLogger.Info()
		if statusCode >= 500 {
			logEvent = httpLogger.Error()
		} else if statusCode >= 400 {
			logEvent = httpLogger.Warn()
		}

		logEvent.
			Str("trace_id", logger.GetTraceId(ctx.Request.Context())).
			Str("method", ctx.Request.Method).
			Str("path", ctx.Request.URL.Path).
			Str("query", ctx.Request.URL.RawQuery).
			Str("ip", ctx.ClientIP()).
			Str("user_agent", ctx.Request.UserAgent()).
			Str("referer", ctx.Request.Referer()).
			Str("protocol", ctx.Request.Proto).
			Str("host", ctx.Request.Host).
			Str("remote_addr", ctx.Request.RemoteAddr).
			Str("request_uri", ctx.Request.RequestURI).
			Int64("content_length", ctx.Request.ContentLength).
			Interface("header", ctx.Request.Header).
			Interface("request_body", sanitizeRequestBody(requestBody, sensitiveFields)).
			Interface("response_body", responseBodyParsed).
			Int("status_code", statusCode).
			Int64("duration_ms", duration.Milliseconds()).
			Msg("HTTP Request Log")
	}
}

func formatFileSize(size int64) string {
	switch {
	case size >= 1<<20:
		return fmt.Sprintf("%.2f MB", float64(size)/(1<<20))
	case size >= 1<<10:
		return fmt.Sprintf("%.2f KB", float64(size)/(1<<10))
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func sanitizeRequestBody(data map[string]any, sensitiveFields []string) map[string]any {

	sanitized := make(map[string]any)

	for key, value := range data {
		lowerKey := strings.ToLower(key)
		shouldMask := false

		for _, s := range sensitiveFields {
			if lowerKey == strings.ToLower(s) {
				shouldMask = true
				break
			}
		}

		if shouldMask {
			sanitized[key] = "*****"
		} else {
			switch v := value.(type) {
			case map[string]any:
				sanitized[key] = sanitizeRequestBody(v, sensitiveFields)
			case []any:
				var sanitizedSlice []any
				for _, item := range v {
					if itemMap, ok := item.(map[string]any); ok {
						sanitizedSlice = append(sanitizedSlice, sanitizeRequestBody(itemMap, sensitiveFields))
					} else {
						sanitizedSlice = append(sanitizedSlice, item)
					}
				}
				sanitized[key] = sanitizedSlice
			default:
				sanitized[key] = value
			}
		}
	}
	return sanitized
}
