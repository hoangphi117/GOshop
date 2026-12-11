package telemetry_test

import (
	"context"
	"encoding/json"
	"testing"

	"goshop/shared/pkg/telemetry"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestOutboxTrace_InjectAndExtractJSON(t *testing.T) {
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

	reqCtx, span := otel.Tracer("test/order").Start(context.Background(), "POST /api/v1/orders")
	defer span.End()

	original := []byte(`{"event_id":"evt-1","order_uuid":"ord-1"}`)
	enriched := telemetry.InjectTraceIntoJSON(reqCtx, original)

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(enriched, &decoded))
	assert.Equal(t, "evt-1", decoded["event_id"])
	assert.NotEmpty(t, decoded["traceparent"])

	// Simulate background outbox worker polling with context.Background()
	restoredCtx := telemetry.ExtractTraceFromJSON(context.Background(), enriched)
	restoredSC := trace.SpanContextFromContext(restoredCtx)
	require.True(t, restoredSC.IsValid())
	assert.Equal(t, span.SpanContext().TraceID(), restoredSC.TraceID())
	assert.Equal(t, span.SpanContext().SpanID(), restoredSC.SpanID())
}
