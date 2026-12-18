package telemetry

import (
	"context"
	"encoding/json"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// InjectTraceIntoJSON embeds W3C traceparent/tracestate from ctx into a JSON
// object payload (such as a transactional outbox row) so async relay workers
// can continue the exact same distributed trace without DB schema changes.
func InjectTraceIntoJSON(ctx context.Context, payload []byte) []byte {
	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	if carrier.Get("traceparent") == "" {
		return payload
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(payload, &obj); err != nil || obj == nil {
		return payload
	}

	for _, k := range []string{"traceparent", "tracestate"} {
		if val := carrier.Get(k); val != "" {
			if raw, mErr := json.Marshal(val); mErr == nil {
				obj[k] = raw
			}
		}
	}

	enriched, err := json.Marshal(obj)
	if err != nil {
		return payload
	}
	return enriched
}

// ExtractTraceFromJSON restores a parent W3C trace context stored inside a
// JSON outbox payload back onto ctx.
func ExtractTraceFromJSON(ctx context.Context, payload []byte) context.Context {
	var fields struct {
		Traceparent string `json:"traceparent"`
		Tracestate  string `json:"tracestate"`
	}
	if err := json.Unmarshal(payload, &fields); err != nil || fields.Traceparent == "" {
		return ctx
	}
	carrier := propagation.MapCarrier{
		"traceparent": fields.Traceparent,
	}
	if fields.Tracestate != "" {
		carrier["tracestate"] = fields.Tracestate
	}
	return otel.GetTextMapPropagator().Extract(ctx, carrier)
}
