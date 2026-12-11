package kafka

import (
	"context"
	"testing"

	"github.com/segmentio/kafka-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

func TestKafkaTraceContext_InjectAndExtractRoundTrip(t *testing.T) {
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

	parentCtx, parentSpan := otel.Tracer("test/producer").Start(context.Background(), "order.checkout")
	defer parentSpan.End()

	headers := injectTraceContext(parentCtx, nil)
	var gotTraceparent string
	for _, h := range headers {
		if h.Key == "traceparent" {
			gotTraceparent = string(h.Value)
		}
	}
	require.NotEmpty(t, gotTraceparent, "traceparent header must be appended to Kafka headers")

	extractedCtx := extractTraceContext(context.Background(), headers)
	extractedSC := trace.SpanContextFromContext(extractedCtx)
	require.True(t, extractedSC.IsValid(), "extracted span context must be valid")
	assert.Equal(t, parentSpan.SpanContext().TraceID(), extractedSC.TraceID(), "consumer must inherit exact producer TraceID")
	assert.Equal(t, parentSpan.SpanContext().SpanID(), extractedSC.SpanID(), "consumer parent must be producer SpanID")

	// Updating an existing traceparent header overwrites in place without duplicates.
	childCtx, childSpan := otel.Tracer("test/relay").Start(extractedCtx, "outbox.relay")
	defer childSpan.End()
	updatedHeaders := injectTraceContext(childCtx, headers)
	count := 0
	for _, h := range updatedHeaders {
		if h.Key == "traceparent" {
			count++
		}
	}
	assert.Equal(t, 1, count, "re-injecting traceparent must overwrite existing header")
	_ = kafka.Header{}
}
