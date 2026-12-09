package service_test

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	orderservice "goshop/services/order/internal/service"
	"goshop/shared/pkg/shipping"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type stubCarrier struct {
	calls atomic.Int32
	fee   float64
	delay time.Duration
}

func (s *stubCarrier) Name() string { return "ghn" }
func (s *stubCarrier) CreateShippingOrder(context.Context, shipping.CreateOrderRequest) (*shipping.CreateOrderResponse, error) {
	return nil, nil
}
func (s *stubCarrier) GetTrackingInfo(context.Context, string) (*shipping.TrackingInfo, error) {
	return nil, nil
}
func (s *stubCarrier) CancelShippingOrder(context.Context, string) error { return nil }
func (s *stubCarrier) CalculateFee(context.Context, shipping.CreateOrderRequest) (float64, error) {
	s.calls.Add(1)
	if s.delay > 0 {
		time.Sleep(s.delay)
	}
	return s.fee, nil
}
func (s *stubCarrier) GetPrintBillURL(context.Context, string) (*shipping.PrintBillResponse, error) {
	return nil, nil
}

func TestOrderShippingValidator_SingleflightAndCache(t *testing.T) {
	carrier := &stubCarrier{fee: 32000, delay: 40 * time.Millisecond}
	factory := shipping.NewShippingFactory(carrier)
	validator := orderservice.NewOrderShippingValidator(factory)

	const goroutines = 50
	var wg sync.WaitGroup
	errs := make(chan error, goroutines)
	fees := make(chan float64, goroutines)

	for range goroutines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fee, err := validator.ValidateOrCalculateShippingFee(context.Background(), "ghn", 1442, "21211", 500, 0, 32000)
			if err != nil {
				errs <- err
				return
			}
			fees <- fee
		}()
	}
	wg.Wait()
	close(errs)
	close(fees)

	for err := range errs {
		require.NoError(t, err)
	}
	count := 0
	for fee := range fees {
		assert.Equal(t, 32000.0, fee)
		count++
	}
	assert.Equal(t, goroutines, count)
	assert.Equal(t, int32(1), carrier.calls.Load(), "50 concurrent calls must coalesce into 1 upstream carrier call")

	// Subsequent call hits TTL cache directly.
	fee, err := validator.ValidateOrCalculateShippingFee(context.Background(), "ghn", 1442, "21211", 500, 0, 0)
	require.NoError(t, err)
	assert.Equal(t, 32000.0, fee)
	assert.Equal(t, int32(1), carrier.calls.Load(), "cached fee must not call carrier again")
}
