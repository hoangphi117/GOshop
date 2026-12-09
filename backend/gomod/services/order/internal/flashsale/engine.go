package flashsale

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"

	fskeys "goshop/shared/pkg/flashsale"
	"goshop/shared/pkg/utils"
)

//go:embed scripts/reserve_flash_sale.lua
var reserveScriptSrc string

//go:embed scripts/release_flash_sale.lua
var releaseScriptSrc string

// Sentinel domain errors mapped to HTTP status codes via utils.AppError.
var (
	ErrSoldOut     = errors.New("flash sale item sold out")
	ErrUserLimit   = errors.New("flash sale per-user limit reached")
	ErrNotActive   = errors.New("flash sale is not active")
	ErrUnavailable = errors.New("flash sale reservation store unavailable")
	ErrInvalidQty  = errors.New("invalid flash sale reservation quantity")
)

// ScriptRunner is the minimal Redis interface required by Engine, satisfied by *redis.Client.
type ScriptRunner interface {
	ScriptLoad(ctx context.Context, script string) *redis.StringCmd
	EvalSha(ctx context.Context, sha1 string, keys []string, args ...any) *redis.Cmd
	Eval(ctx context.Context, script string, keys []string, args ...any) *redis.Cmd
	HGetAll(ctx context.Context, key string) *redis.MapStringStringCmd
}

// ReserveItemRequest describes a single canonical item reservation.
type ReserveItemRequest struct {
	OrderUUID        string
	UserUUID         string
	SaleUUID         string
	ItemKey          string
	Quantity         int32
	ExpectedSaleUUID string
}

// ReserveResult captures a successful slot reservation.
type ReserveResult struct {
	SaleUUID string
	ItemKey  string
	Quantity int32
	Price    float64
}

// ReleaseResult captures the outcome of ReleaseOrder.
type ReleaseResult struct {
	Status        string // "RELEASED" or "NOOP"
	ReleasedCount int64
}

// Engine executes atomic Redis Lua flash-sale reservations and idempotent releases
// using SCRIPT LOAD + EVALSHA with automatic NOSCRIPT fallback.
type Engine struct {
	rdb ScriptRunner

	mu         sync.RWMutex
	reserveSHA string
	releaseSHA string
}

// NewEngine creates a Flash Sale Lua engine backed by Redis.
func NewEngine(rdb ScriptRunner) *Engine {
	return &Engine{rdb: rdb}
}

// LookupItem checks variant-scoped metadata first (when variantUUID != "") and falls back
// to product-wide metadata. Returns (meta, true, nil) if an item hash exists, (zero, false, nil)
// if the product is not enrolled in a flash sale, or an error on Redis/parse failure.
func (e *Engine) LookupItem(ctx context.Context, productUUID, variantUUID string) (fskeys.ItemMeta, bool, error) {
	if e == nil || e.rdb == nil {
		return fskeys.ItemMeta{}, false, nil
	}

	candidates := make([]string, 0, 2)
	if strings.TrimSpace(variantUUID) != "" {
		candidates = append(candidates, fskeys.KeyItem(productUUID, variantUUID))
	}
	candidates = append(candidates, fskeys.KeyItem(productUUID, ""))

	for _, key := range candidates {
		fields, err := e.rdb.HGetAll(ctx, key).Result()
		if err != nil {
			return fskeys.ItemMeta{}, false, utils.WrapError(utils.ErrCodeServiceUnavailable, "Flash sale service unavailable, please try again", fmt.Errorf("%w: %v", ErrUnavailable, err))
		}
		if len(fields) == 0 {
			continue
		}
		meta, parseErr := fskeys.ParseItemMeta(fields)
		if parseErr != nil {
			return fskeys.ItemMeta{}, false, utils.WrapError(utils.ErrCodeServiceUnavailable, "Flash sale metadata is corrupted, please try again", fmt.Errorf("%w: %v", ErrUnavailable, parseErr))
		}
		return meta, true, nil
	}

	return fskeys.ItemMeta{}, false, nil
}

// ReserveItem atomically reserves slots for a single canonical item_key.
func (e *Engine) ReserveItem(ctx context.Context, req ReserveItemRequest) (*ReserveResult, error) {
	if e == nil || e.rdb == nil {
		return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Flash sale service unavailable, please try again", ErrUnavailable)
	}
	if req.Quantity <= 0 {
		return nil, utils.WrapError(utils.ErrCodeBadRequest, "Invalid flash sale quantity", ErrInvalidQty)
	}

	expectedSale := strings.TrimSpace(req.ExpectedSaleUUID)
	if expectedSale == "" {
		expectedSale = strings.TrimSpace(req.SaleUUID)
	}

	keys := []string{
		fskeys.KeyItemByItemKey(req.ItemKey),
		fskeys.KeyStock(req.SaleUUID, req.ItemKey),
		fskeys.KeyUser(req.SaleUUID, req.ItemKey, req.UserUUID),
		fskeys.KeyReservation(req.OrderUUID, req.ItemKey),
		fskeys.KeyOrderReservations(req.OrderUUID),
	}
	args := []any{
		strconv.FormatInt(int64(req.Quantity), 10),
		req.UserUUID,
		expectedSale,
	}

	raw, err := e.execScript(ctx, true, keys, args...)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Flash sale service unavailable, please try again", fmt.Errorf("%w: %v", ErrUnavailable, err))
	}

	status, priceStr, err := parsePairReply(raw)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Unexpected flash sale response", fmt.Errorf("%w: %v", ErrUnavailable, err))
	}

	switch status {
	case "OK":
		price, pErr := strconv.ParseFloat(priceStr, 64)
		if pErr != nil || price <= 0 {
			return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Invalid flash sale price returned", fmt.Errorf("%w: %q", ErrUnavailable, priceStr))
		}
		return &ReserveResult{
			SaleUUID: req.SaleUUID,
			ItemKey:  req.ItemKey,
			Quantity: req.Quantity,
			Price:    price,
		}, nil
	case "SOLD_OUT":
		return nil, utils.WrapError(utils.ErrCodeConflict, "This flash sale item is sold out", ErrSoldOut)
	case "USER_LIMIT":
		return nil, utils.WrapError(utils.ErrCodeConflict, "You have reached the purchase limit for this flash sale item", ErrUserLimit)
	case "NOT_ACTIVE":
		return nil, utils.WrapError(utils.ErrCodeConflict, "This flash sale is not active", ErrNotActive)
	case "MISSING_KEYS":
		return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Flash sale inventory is temporarily unavailable, please try again", ErrUnavailable)
	case "INVALID_QTY":
		return nil, utils.WrapError(utils.ErrCodeBadRequest, "Invalid flash sale quantity", ErrInvalidQty)
	default:
		return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Unexpected flash sale status", fmt.Errorf("%w: %s", ErrUnavailable, status))
	}
}

// ReserveOrderItems reserves one or more flash-sale items for a single order.
// Duplicate lines sharing the same canonical item_key (e.g. two variants of a product-wide sale)
// are consolidated before reservation so the per-user limit and stock check apply to the combined
// quantity. If any item fails, every previously reserved item for orderUUID is atomically rolled
// back via ReleaseOrder using a detached context.
func (e *Engine) ReserveOrderItems(ctx context.Context, orderUUID, userUUID string, items []ReserveItemRequest) ([]ReserveResult, error) {
	if len(items) == 0 {
		return nil, nil
	}

	// Consolidate lines sharing the same canonical item_key while preserving deterministic order.
	consolidated := make([]ReserveItemRequest, 0, len(items))
	idxByKey := make(map[string]int, len(items))
	for _, it := range items {
		if idx, exists := idxByKey[it.ItemKey]; exists {
			consolidated[idx].Quantity += it.Quantity
			continue
		}
		it.OrderUUID = orderUUID
		it.UserUUID = userUUID
		idxByKey[it.ItemKey] = len(consolidated)
		consolidated = append(consolidated, it)
	}

	results := make([]ReserveResult, 0, len(consolidated))
	for _, req := range consolidated {
		res, err := e.ReserveItem(ctx, req)
		if err != nil {
			if len(results) > 0 {
				relCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
				_, _ = e.ReleaseOrder(relCtx, orderUUID)
				cancel()
			}
			return nil, err
		}
		results = append(results, *res)
	}
	return results, nil
}

// ReleaseOrder idempotently releases every flash-sale reservation recorded for orderUUID.
func (e *Engine) ReleaseOrder(ctx context.Context, orderUUID string) (ReleaseResult, error) {
	if e == nil || e.rdb == nil {
		return ReleaseResult{}, utils.WrapError(utils.ErrCodeServiceUnavailable, "Flash sale service unavailable, please try again", ErrUnavailable)
	}

	keys := []string{fskeys.KeyOrderReservations(orderUUID)}
	raw, err := e.execScript(ctx, false, keys, orderUUID)
	if err != nil {
		return ReleaseResult{}, utils.WrapError(utils.ErrCodeServiceUnavailable, "Failed to release flash sale reservation", fmt.Errorf("%w: %v", ErrUnavailable, err))
	}

	vals, ok := raw.([]any)
	if !ok || len(vals) < 2 {
		return ReleaseResult{}, fmt.Errorf("unexpected release reply type %T", raw)
	}
	status := fmt.Sprint(vals[0])
	count, err := toInt64(vals[1])
	if err != nil {
		return ReleaseResult{}, fmt.Errorf("invalid release count: %w", err)
	}
	return ReleaseResult{Status: status, ReleasedCount: count}, nil
}

func (e *Engine) execScript(ctx context.Context, isReserve bool, keys []string, args ...any) (any, error) {
	src := releaseScriptSrc
	if isReserve {
		src = reserveScriptSrc
	}

	sha, err := e.getOrLoadSHA(ctx, isReserve, src)
	if err != nil {
		// Fall back to direct EVAL if SCRIPT LOAD failed (e.g. restricted proxy).
		return e.rdb.Eval(ctx, src, keys, args...).Result()
	}

	res, err := e.rdb.EvalSha(ctx, sha, keys, args...).Result()
	if err != nil && isNoScriptErr(err) {
		e.clearSHA(isReserve)
		reloadedSHA, loadErr := e.getOrLoadSHA(ctx, isReserve, src)
		if loadErr != nil {
			return e.rdb.Eval(ctx, src, keys, args...).Result()
		}
		res, err = e.rdb.EvalSha(ctx, reloadedSHA, keys, args...).Result()
		if err != nil && isNoScriptErr(err) {
			return e.rdb.Eval(ctx, src, keys, args...).Result()
		}
	}
	return res, err
}

func (e *Engine) getOrLoadSHA(ctx context.Context, isReserve bool, src string) (string, error) {
	e.mu.RLock()
	var sha string
	if isReserve {
		sha = e.reserveSHA
	} else {
		sha = e.releaseSHA
	}
	e.mu.RUnlock()
	if sha != "" {
		return sha, nil
	}

	loaded, err := e.rdb.ScriptLoad(ctx, src).Result()
	if err != nil {
		return "", err
	}

	e.mu.Lock()
	if isReserve {
		e.reserveSHA = loaded
	} else {
		e.releaseSHA = loaded
	}
	e.mu.Unlock()
	return loaded, nil
}

func (e *Engine) clearSHA(isReserve bool) {
	e.mu.Lock()
	if isReserve {
		e.reserveSHA = ""
	} else {
		e.releaseSHA = ""
	}
	e.mu.Unlock()
}

func isNoScriptErr(err error) bool {
	return err != nil && strings.Contains(strings.ToUpper(err.Error()), "NOSCRIPT")
}

func parsePairReply(raw any) (string, string, error) {
	vals, ok := raw.([]any)
	if !ok || len(vals) < 2 {
		return "", "", fmt.Errorf("unexpected lua reply %T", raw)
	}
	return fmt.Sprint(vals[0]), fmt.Sprint(vals[1]), nil
}

func toInt64(v any) (int64, error) {
	switch n := v.(type) {
	case int64:
		return n, nil
	case int:
		return int64(n), nil
	case string:
		return strconv.ParseInt(n, 10, 64)
	default:
		return 0, fmt.Errorf("cannot convert %T to int64", v)
	}
}
