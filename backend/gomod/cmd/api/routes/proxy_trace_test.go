package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestOtelProxyTransport_PropagatesTraceparent(t *testing.T) {
	prevTP := otel.GetTracerProvider()
	prevProp := otel.GetTextMapPropagator()
	tp := sdktrace.NewTracerProvider()
	otel.SetTracerProvider(tp)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))
	t.Cleanup(func() {
		otel.SetTracerProvider(prevTP)
		otel.SetTextMapPropagator(prevProp)
		_ = tp.Shutdown(context.Background())
	})

	var receivedTraceparent string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedTraceparent = r.Header.Get("traceparent")
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	rt := newProxyTransport()
	parentCtx, parentSpan := otel.Tracer("test/gateway").Start(context.Background(), "POST /api/v1/orders")
	defer parentSpan.End()

	req, err := http.NewRequestWithContext(parentCtx, http.MethodPost, upstream.URL+"/api/v1/orders", nil)
	require.NoError(t, err)

	resp, err := rt.RoundTrip(req)
	require.NoError(t, err)
	_ = resp.Body.Close()

	require.NotEmpty(t, receivedTraceparent, "upstream service must receive W3C traceparent header")
	extracted := otel.GetTextMapPropagator().Extract(context.Background(), propagation.HeaderCarrier{"Traceparent": []string{receivedTraceparent}})
	sc := trace.SpanContextFromContext(extracted)
	require.True(t, sc.IsValid())
	assert.Equal(t, parentSpan.SpanContext().TraceID(), sc.TraceID(), "upstream must share exact Gateway TraceID")
}
