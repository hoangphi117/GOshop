package service

import (
	"context"
	"fmt"
	"goshop/shared/pkg/shipping"
	"goshop/shared/pkg/utils"
	"math"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
)

const (
	shippingFeeCacheTTL        = 5 * time.Minute
	shippingFeeCacheMaxEntries = 2000
	shippingFeeUpstreamTimeout = 5 * time.Second
)

type cachedShippingFee struct {
	fee       float64
	expiresAt time.Time
}

type orderShippingValidator struct {
	factory *shipping.ShippingFactory

	mu    sync.RWMutex
	cache map[string]cachedShippingFee
	sf    singleflight.Group
}

// NewOrderShippingValidator creates an OrderShippingValidatorPort with TTL caching
// and singleflight coalescing so checkout bursts do not stampede external carrier APIs.
func NewOrderShippingValidator(factory *shipping.ShippingFactory) OrderShippingValidatorPort {
	return &orderShippingValidator{
		factory: factory,
		cache:   make(map[string]cachedShippingFee),
	}
}

func (v *orderShippingValidator) getCachedFee(key string, now time.Time) (float64, bool) {
	v.mu.RLock()
	entry, ok := v.cache[key]
	v.mu.RUnlock()
	if !ok || now.After(entry.expiresAt) {
		return 0, false
	}
	return entry.fee, true
}

func (v *orderShippingValidator) setCachedFee(key string, fee float64, now time.Time) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.cache) >= shippingFeeCacheMaxEntries {
		// Evict expired entries first; if still full, reset to keep memory bounded.
		for k, entry := range v.cache {
			if now.After(entry.expiresAt) {
				delete(v.cache, k)
			}
		}
		if len(v.cache) >= shippingFeeCacheMaxEntries {
			v.cache = make(map[string]cachedShippingFee)
		}
	}
	v.cache[key] = cachedShippingFee{
		fee:       fee,
		expiresAt: now.Add(shippingFeeCacheTTL),
	}
}

func (v *orderShippingValidator) ValidateOrCalculateShippingFee(
	ctx context.Context,
	provider string,
	districtID int,
	wardCode string,
	totalWeight int,
	insuranceValue float64,
	declaredFee float64,
) (float64, error) {
	if v.factory == nil {
		return 0, utils.NewError(utils.ErrCodeServiceUnavailable, "Unable to calculate shipping fee, please try again")
	}

	cleanProvider := strings.ToLower(strings.TrimSpace(provider))
	if cleanProvider == "" {
		cleanProvider = "ghn"
	}

	carrier, err := v.factory.GetProvider(cleanProvider)
	if err != nil {
		return 0, utils.NewError(utils.ErrCodeBadRequest, fmt.Sprintf("Unsupported shipping provider: %s", provider))
	}

	if totalWeight <= 0 {
		totalWeight = 500 // default 500g
	}

	cleanWard := strings.TrimSpace(wardCode)
	cacheKey := fmt.Sprintf("%s:%d:%s:%d:%.0f", cleanProvider, districtID, cleanWard, totalWeight, insuranceValue)

	var calculatedFee float64
	if cached, ok := v.getCachedFee(cacheKey, time.Now()); ok {
		calculatedFee = cached
	} else {
		req := shipping.CreateOrderRequest{
			ToDistrictID:   districtID,
			ToWardCode:     cleanWard,
			Weight:         totalWeight,
			Length:         20,
			Width:          15,
			Height:         10,
			InsuranceValue: insuranceValue,
		}

		val, sfErr, _ := v.sf.Do(cacheKey, func() (any, error) {
			if again, ok := v.getCachedFee(cacheKey, time.Now()); ok {
				return again, nil
			}
			// Detach from a single caller's cancellation so one aborted request
			// does not fail all coalesced waiters in a checkout burst.
			callCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shippingFeeUpstreamTimeout)
			defer cancel()

			fee, cErr := carrier.CalculateFee(callCtx, req)
			if cErr != nil {
				return 0.0, cErr
			}
			v.setCachedFee(cacheKey, fee, time.Now())
			return fee, nil
		})
		if sfErr != nil {
			return 0, utils.WrapError(utils.ErrCodeServiceUnavailable, "Unable to calculate shipping fee, please try again", sfErr)
		}
		calculatedFee = val.(float64)
	}

	// Tolerance check: allow minor round-off differences (within 1,000 VND)
	if declaredFee > 0 && math.Abs(declaredFee-calculatedFee) <= 1000 {
		return declaredFee, nil
	}

	// Authoritative carrier fee wins (prevents client tamper: e.g. client sent 0)
	return calculatedFee, nil
}
