package consumer

import (
	"context"
	"encoding/json"

	"goshop/contracts/events"
	catalogservice "goshop/services/catalog/internal/service"
	"goshop/shared/pkg/logger"
	"goshop/shared/pkg/messaging"
)

// FlashSaleOrderConsumer keeps flash_sale_sales + flash_sale_items.sold_count
// synchronized with order.created and order.cancelled events (idempotent by PK).
type FlashSaleOrderConsumer struct {
	svc catalogservice.FlashSaleService
}

func NewFlashSaleOrderConsumer(svc catalogservice.FlashSaleService) *FlashSaleOrderConsumer {
	return &FlashSaleOrderConsumer{svc: svc}
}

func (c *FlashSaleOrderConsumer) HandleOrderEvent(headers messaging.Header, body []byte) error {
	eventType := ""
	if headers != nil {
		if raw, ok := headers["event_type"]; ok {
			eventType = raw
		}
	}
	if eventType == "" {
		var env struct {
			EventType string `json:"event_type"`
		}
		_ = json.Unmarshal(body, &env)
		eventType = env.EventType
	}

	switch eventType {
	case events.RoutingKeyOrderCreated:
		return c.HandleOrderCreated(headers, body)
	case events.RoutingKeyOrderCancelled:
		return c.HandleOrderCancelled(headers, body)
	default:
		return nil
	}
}

func (c *FlashSaleOrderConsumer) HandleOrderCreated(_ messaging.Header, body []byte) error {
	if c.svc == nil {
		return nil
	}
	var evt events.OrderCreatedEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		logger.Log.Warn().Err(err).Msg("Dropping malformed order.created event in flash sale consumer")
		return nil
	}
	return c.svc.ApplyOrderCreated(context.Background(), evt)
}

func (c *FlashSaleOrderConsumer) HandleOrderCancelled(_ messaging.Header, body []byte) error {
	if c.svc == nil {
		return nil
	}
	var evt events.OrderCancelledEvent
	if err := json.Unmarshal(body, &evt); err != nil {
		logger.Log.Warn().Err(err).Msg("Dropping malformed order.cancelled event in flash sale consumer")
		return nil
	}
	return c.svc.ApplyOrderCancelled(context.Background(), evt)
}
