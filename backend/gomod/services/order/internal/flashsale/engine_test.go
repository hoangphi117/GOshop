package flashsale

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	fskeys "goshop/shared/pkg/flashsale"
	"goshop/shared/pkg/utils"
)

// =============================================================================
// Pure Unit Tests (always run, no external Redis required)
// =============================================================================

type fakeScriptRunner struct {
	mu           sync.Mutex
	loadCalls    int
	evalShaCalls int
	evalCalls    int
	loadErr      error
	evalShaFn    func(call int, sha string, keys []string, args ...any) (any, error)
	evalFn       func(script string, keys []string, args ...any) (any, error)
	hashes       map[string]map[string]string
}

func (f *fakeScriptRunner) ScriptLoad(_ context.Context, _ string) *redis.StringCmd {
	f.mu.Lock()
	f.loadCalls++
	err := f.loadErr
	sha := fmt.Sprintf("sha-%d", f.loadCalls)
	f.mu.Unlock()
	if err != nil {
		return redis.NewStringResult("", err)
	}
	return redis.NewStringResult(sha, nil)
}

func (f *fakeScriptRunner) EvalSha(_ context.Context, sha1 string, keys []string, args ...any) *redis.Cmd {
	f.mu.Lock()
	f.evalShaCalls++
	call := f.evalShaCalls
	fn := f.evalShaFn
	f.mu.Unlock()
	if fn == nil {
		return redis.NewCmdResult([]any{"OK", "99.00"}, nil)
	}
	val, err := fn(call, sha1, keys, args...)
	return redis.NewCmdResult(val, err)
}

func (f *fakeScriptRunner) Eval(_ context.Context, script string, keys []string, args ...any) *redis.Cmd {
	f.mu.Lock()
	f.evalCalls++
	fn := f.evalFn
	f.mu.Unlock()
	if fn == nil {
		return redis.NewCmdResult([]any{"OK", "99.00"}, nil)
	}
	val, err := fn(script, keys, args...)
	return redis.NewCmdResult(val, err)
}

func (f *fakeScriptRunner) HGetAll(_ context.Context, key string) *redis.MapStringStringCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hashes == nil {
		return redis.NewMapStringStringResult(map[string]string{}, nil)
	}
	if m, ok := f.hashes[key]; ok {
		return redis.NewMapStringStringResult(m, nil)
	}
	return redis.NewMapStringStringResult(map[string]string{}, nil)
}

func TestEngine_EvalShaNoScriptFallback(t *testing.T) {
	fake := &fakeScriptRunner{
		evalShaFn: func(call int, _ string, _ []string, _ ...any) (any, error) {
			if call == 1 {
				return nil, errors.New("NOSCRIPT No matching script. Please use EVAL.")
			}
			return []any{"OK", "199.50"}, nil
		},
	}

	eng := NewEngine(fake)
	res, err := eng.ReserveItem(context.Background(), ReserveItemRequest{
		OrderUUID: "ord-1",
		UserUUID:  "usr-1",
		SaleUUID:  "sale-1",
		ItemKey:   "prod-1",
		Quantity:  1,
	})
	require.NoError(t, err)
	assert.Equal(t, 199.50, res.Price)
	assert.Equal(t, 2, fake.loadCalls, "must reload script after NOSCRIPT")
	assert.Equal(t, 2, fake.evalShaCalls)
	assert.Equal(t, 0, fake.evalCalls)
}

func TestEngine_LookupItemVariantPrecedence(t *testing.T) {
	prod := uuid.New().String()
	variant := uuid.New().String()
	sale := uuid.New().String()

	fake := &fakeScriptRunner{
		hashes: map[string]map[string]string{
			fskeys.KeyItem(prod, ""): {
				"sale_uuid": sale, "item_key": prod, "price": "500.00", "limit": "2", "start": "100", "end": "200",
			},
			fskeys.KeyItem(prod, variant): {
				"sale_uuid": sale, "item_key": prod + ":" + variant, "price": "450.00", "limit": "1", "start": "100", "end": "200",
			},
		},
	}

	eng := NewEngine(fake)

	// Variant-scoped entry wins over product-wide entry when variant matches.
	metaV, ok, err := eng.LookupItem(context.Background(), prod, variant)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, prod+":"+variant, metaV.ItemKey)
	assert.Equal(t, 450.00, metaV.Price)

	// Other variant falls back to product-wide entry with canonical item_key = prod.
	otherVariant := uuid.New().String()
	metaP, ok, err := eng.LookupItem(context.Background(), prod, otherVariant)
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, prod, metaP.ItemKey)
	assert.Equal(t, 500.00, metaP.Price)
}

func TestEngine_ReserveOrderItems_ConsolidatesAndRollsBackOnPartialFailure(t *testing.T) {
	var seenCalls []string
	released := false
	fake := &fakeScriptRunner{
		evalShaFn: func(_ int, _ string, keys []string, args ...any) (any, error) {
			if len(keys) == 1 {
				released = true
				return []any{"RELEASED", int64(1)}, nil
			}
			seenCalls = append(seenCalls, fmt.Sprintf("%s:qty=%v", keys[0], args[0]))
			if keys[0] == "fs:item:p2" {
				return []any{"SOLD_OUT", ""}, nil
			}
			return []any{"OK", "100.00"}, nil
		},
	}

	eng := NewEngine(fake)
	_, err := eng.ReserveOrderItems(context.Background(), "ord-multi", "usr-1", []ReserveItemRequest{
		{SaleUUID: "sale-1", ItemKey: "p1", Quantity: 1},
		{SaleUUID: "sale-1", ItemKey: "p1", Quantity: 2}, // consolidated -> qty=3
		{SaleUUID: "sale-1", ItemKey: "p2", Quantity: 1}, // fails SOLD_OUT -> triggers rollback
	})
	require.Error(t, err)
	assert.ErrorIs(t, err, ErrSoldOut)
	var appErr *utils.AppError
	require.ErrorAs(t, err, &appErr)
	assert.Equal(t, utils.ErrCodeConflict, appErr.Code)
	assert.Equal(t, []string{"fs:item:p1:qty=3", "fs:item:p2:qty=1"}, seenCalls)
	assert.True(t, released, "partial reservation must trigger ReleaseOrder rollback")
}

func TestEngine_ErrorStatusMapping(t *testing.T) {
	cases := []struct {
		luaStatus string
		wantErr   error
		wantCode  utils.ErrorCode
	}{
		{"SOLD_OUT", ErrSoldOut, utils.ErrCodeConflict},
		{"USER_LIMIT", ErrUserLimit, utils.ErrCodeConflict},
		{"NOT_ACTIVE", ErrNotActive, utils.ErrCodeConflict},
		{"MISSING_KEYS", ErrUnavailable, utils.ErrCodeServiceUnavailable},
		{"INVALID_QTY", ErrInvalidQty, utils.ErrCodeBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.luaStatus, func(t *testing.T) {
			fake := &fakeScriptRunner{
				evalShaFn: func(_ int, _ string, _ []string, _ ...any) (any, error) {
					return []any{tc.luaStatus, ""}, nil
				},
			}
			_, err := NewEngine(fake).ReserveItem(context.Background(), ReserveItemRequest{
				OrderUUID: "o", UserUUID: "u", SaleUUID: "s", ItemKey: "p", Quantity: 1,
			})
			require.Error(t, err)
			assert.ErrorIs(t, err, tc.wantErr)
			var appErr *utils.AppError
			require.ErrorAs(t, err, &appErr)
			assert.Equal(t, tc.wantCode, appErr.Code)
		})
	}
}

// =============================================================================
// Real Redis Lua Tests (concurrency, idempotency, Redis TIME window, rollback)
// Follows repo convention: connects to REDIS_ADDR (default localhost:6379), DB 15,
// and skips cleanly when local Redis is unavailable.
// =============================================================================

func newTestRedis(t *testing.T) *redis.Client {
	t.Helper()
	addr := os.Getenv("REDIS_ADDR")
	if addr == "" {
		addr = "localhost:6379"
	}
	rdb := redis.NewClient(&redis.Options{
		Addr:     addr,
		Password: os.Getenv("REDIS_PASSWORD"),
		DB:       15,
	})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		_ = rdb.Close()
		t.Skipf("redis not available at %s: %v", addr, err)
	}
	t.Cleanup(func() { _ = rdb.Close() })
	return rdb
}

func seedFlashItem(t *testing.T, rdb *redis.Client, meta fskeys.ItemMeta, stock int32) {
	t.Helper()
	ctx := context.Background()
	itemKey := fskeys.KeyItemByItemKey(meta.ItemKey)
	stockKey := fskeys.KeyStock(meta.SaleUUID, meta.ItemKey)
	require.NoError(t, rdb.HSet(ctx, itemKey, meta.ToRedisHash()).Err())
	require.NoError(t, rdb.Set(ctx, stockKey, stock, 0).Err())
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(), itemKey, stockKey)
	})
}

func redisServerNow(t *testing.T, rdb *redis.Client) int64 {
	t.Helper()
	tm, err := rdb.Time(context.Background()).Result()
	require.NoError(t, err)
	return tm.Unix()
}

func TestRedisLua_Concurrency_100Goroutines5Slots(t *testing.T) {
	rdb := newTestRedis(t)
	ctx := context.Background()
	now := redisServerNow(t, rdb)

	saleUUID := uuid.New().String()
	prodUUID := uuid.New().String()
	meta := fskeys.ItemMeta{
		SaleUUID:  saleUUID,
		ItemKey:   prodUUID,
		Price:     99000,
		Limit:     1,
		StartUnix: now - 60,
		EndUnix:   now + 600,
	}
	seedFlashItem(t, rdb, meta, 5)

	eng := NewEngine(rdb)
	const workers = 100
	var okCount atomic.Int32
	var soldOutCount atomic.Int32
	var otherErrCount atomic.Int32

	orderUUIDs := make([]string, workers)
	userUUIDs := make([]string, workers)
	for i := 0; i < workers; i++ {
		orderUUIDs[i] = uuid.New().String()
		userUUIDs[i] = uuid.New().String()
	}
	t.Cleanup(func() {
		for i := 0; i < workers; i++ {
			_ = rdb.Del(context.Background(),
				fskeys.KeyUser(saleUUID, prodUUID, userUUIDs[i]),
				fskeys.KeyReservation(orderUUIDs[i], prodUUID),
				fskeys.KeyOrderReservations(orderUUIDs[i]),
			)
		}
	})

	startGate := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			<-startGate
			res, err := eng.ReserveItem(ctx, ReserveItemRequest{
				OrderUUID: orderUUIDs[idx],
				UserUUID:  userUUIDs[idx],
				SaleUUID:  saleUUID,
				ItemKey:   prodUUID,
				Quantity:  1,
			})
			if err == nil && res != nil {
				okCount.Add(1)
				return
			}
			if errors.Is(err, ErrSoldOut) {
				soldOutCount.Add(1)
				return
			}
			otherErrCount.Add(1)
		}(i)
	}
	close(startGate)
	wg.Wait()

	assert.Equal(t, int32(5), okCount.Load(), "exactly 5 goroutines must win")
	assert.Equal(t, int32(95), soldOutCount.Load(), "remaining 95 must receive SOLD_OUT")
	assert.Equal(t, int32(0), otherErrCount.Load(), "zero unexpected errors")

	rem, err := rdb.Get(ctx, fskeys.KeyStock(saleUUID, prodUUID)).Int()
	require.NoError(t, err)
	assert.Equal(t, 0, rem)

	// Verify active fs:* keys have NO TTL (-1) so volatile-lru never evicts them.
	ttl, err := rdb.TTL(ctx, fskeys.KeyStock(saleUUID, prodUUID)).Result()
	require.NoError(t, err)
	assert.Equal(t, time.Duration(-1), ttl)
}

func TestRedisLua_Idempotency_ReserveTwiceReleaseTwice(t *testing.T) {
	rdb := newTestRedis(t)
	ctx := context.Background()
	now := redisServerNow(t, rdb)

	saleUUID := uuid.New().String()
	prodUUID := uuid.New().String()
	orderUUID := uuid.New().String()
	userUUID := uuid.New().String()

	seedFlashItem(t, rdb, fskeys.ItemMeta{
		SaleUUID:  saleUUID,
		ItemKey:   prodUUID,
		Price:     150000,
		Limit:     2,
		StartUnix: now - 60,
		EndUnix:   now + 600,
	}, 10)
	t.Cleanup(func() {
		_ = rdb.Del(context.Background(),
			fskeys.KeyUser(saleUUID, prodUUID, userUUID),
			fskeys.KeyReservation(orderUUID, prodUUID),
			fskeys.KeyOrderReservations(orderUUID),
		)
	})

	eng := NewEngine(rdb)
	req := ReserveItemRequest{
		OrderUUID: orderUUID,
		UserUUID:  userUUID,
		SaleUUID:  saleUUID,
		ItemKey:   prodUUID,
		Quantity:  2,
	}

	// Reserve twice with the same orderUUID -> decremented ONCE.
	res1, err := eng.ReserveItem(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, float64(150000), res1.Price)

	res2, err := eng.ReserveItem(ctx, req)
	require.NoError(t, err)
	assert.Equal(t, float64(150000), res2.Price)

	stockAfterReserve, err := rdb.Get(ctx, fskeys.KeyStock(saleUUID, prodUUID)).Int()
	require.NoError(t, err)
	assert.Equal(t, 8, stockAfterReserve)

	userAfterReserve, err := rdb.Get(ctx, fskeys.KeyUser(saleUUID, prodUUID, userUUID)).Int()
	require.NoError(t, err)
	assert.Equal(t, 2, userAfterReserve)

	// Release twice -> incremented ONCE.
	rel1, err := eng.ReleaseOrder(ctx, orderUUID)
	require.NoError(t, err)
	assert.Equal(t, "RELEASED", rel1.Status)
	assert.Equal(t, int64(1), rel1.ReleasedCount)

	rel2, err := eng.ReleaseOrder(ctx, orderUUID)
	require.NoError(t, err)
	assert.Equal(t, "NOOP", rel2.Status)
	assert.Equal(t, int64(0), rel2.ReleasedCount)

	stockAfterRelease, err := rdb.Get(ctx, fskeys.KeyStock(saleUUID, prodUUID)).Int()
	require.NoError(t, err)
	assert.Equal(t, 10, stockAfterRelease)

	userAfterRelease, err := rdb.Get(ctx, fskeys.KeyUser(saleUUID, prodUUID, userUUID)).Int()
	require.NoError(t, err)
	assert.Equal(t, 0, userAfterRelease)
}

func TestRedisLua_WindowAndUserLimitAndMissingKeys(t *testing.T) {
	rdb := newTestRedis(t)
	ctx := context.Background()
	now := redisServerNow(t, rdb)
	eng := NewEngine(rdb)

	t.Run("before start -> NOT_ACTIVE", func(t *testing.T) {
		saleUUID := uuid.New().String()
		prodUUID := uuid.New().String()
		seedFlashItem(t, rdb, fskeys.ItemMeta{
			SaleUUID: saleUUID, ItemKey: prodUUID, Price: 100, Limit: 2,
			StartUnix: now + 300, EndUnix: now + 600,
		}, 10)
		_, err := eng.ReserveItem(ctx, ReserveItemRequest{
			OrderUUID: uuid.New().String(), UserUUID: uuid.New().String(),
			SaleUUID: saleUUID, ItemKey: prodUUID, Quantity: 1,
		})
		assert.ErrorIs(t, err, ErrNotActive)
	})

	t.Run("after end -> NOT_ACTIVE", func(t *testing.T) {
		saleUUID := uuid.New().String()
		prodUUID := uuid.New().String()
		seedFlashItem(t, rdb, fskeys.ItemMeta{
			SaleUUID: saleUUID, ItemKey: prodUUID, Price: 100, Limit: 2,
			StartUnix: now - 600, EndUnix: now - 10,
		}, 10)
		_, err := eng.ReserveItem(ctx, ReserveItemRequest{
			OrderUUID: uuid.New().String(), UserUUID: uuid.New().String(),
			SaleUUID: saleUUID, ItemKey: prodUUID, Quantity: 1,
		})
		assert.ErrorIs(t, err, ErrNotActive)
	})

	t.Run("exceeds per-user limit -> USER_LIMIT", func(t *testing.T) {
		saleUUID := uuid.New().String()
		prodUUID := uuid.New().String()
		userUUID := uuid.New().String()
		ord1 := uuid.New().String()
		ord2 := uuid.New().String()
		seedFlashItem(t, rdb, fskeys.ItemMeta{
			SaleUUID: saleUUID, ItemKey: prodUUID, Price: 100, Limit: 1,
			StartUnix: now - 60, EndUnix: now + 600,
		}, 10)
		t.Cleanup(func() {
			_ = rdb.Del(context.Background(),
				fskeys.KeyUser(saleUUID, prodUUID, userUUID),
				fskeys.KeyReservation(ord1, prodUUID),
				fskeys.KeyOrderReservations(ord1),
				fskeys.KeyReservation(ord2, prodUUID),
				fskeys.KeyOrderReservations(ord2),
			)
		})

		_, err := eng.ReserveItem(ctx, ReserveItemRequest{
			OrderUUID: ord1, UserUUID: userUUID, SaleUUID: saleUUID, ItemKey: prodUUID, Quantity: 1,
		})
		require.NoError(t, err)

		_, err = eng.ReserveItem(ctx, ReserveItemRequest{
			OrderUUID: ord2, UserUUID: userUUID, SaleUUID: saleUUID, ItemKey: prodUUID, Quantity: 1,
		})
		assert.ErrorIs(t, err, ErrUserLimit)
	})

	t.Run("missing stock key during active window -> fail closed 503", func(t *testing.T) {
		saleUUID := uuid.New().String()
		prodUUID := uuid.New().String()
		meta := fskeys.ItemMeta{
			SaleUUID: saleUUID, ItemKey: prodUUID, Price: 100, Limit: 2,
			StartUnix: now - 60, EndUnix: now + 600,
		}
		itemKey := fskeys.KeyItemByItemKey(meta.ItemKey)
		require.NoError(t, rdb.HSet(ctx, itemKey, meta.ToRedisHash()).Err())
		t.Cleanup(func() { _ = rdb.Del(context.Background(), itemKey) })

		_, err := eng.ReserveItem(ctx, ReserveItemRequest{
			OrderUUID: uuid.New().String(), UserUUID: uuid.New().String(),
			SaleUUID: saleUUID, ItemKey: prodUUID, Quantity: 1,
		})
		assert.ErrorIs(t, err, ErrUnavailable)
		var appErr *utils.AppError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, utils.ErrCodeServiceUnavailable, appErr.Code)
	})

	t.Run("multi-item order rollback on second item SOLD_OUT", func(t *testing.T) {
		saleUUID := uuid.New().String()
		p1 := uuid.New().String()
		p2 := uuid.New().String()
		orderUUID := uuid.New().String()
		userUUID := uuid.New().String()

		seedFlashItem(t, rdb, fskeys.ItemMeta{
			SaleUUID: saleUUID, ItemKey: p1, Price: 100, Limit: 2,
			StartUnix: now - 60, EndUnix: now + 600,
		}, 5)
		seedFlashItem(t, rdb, fskeys.ItemMeta{
			SaleUUID: saleUUID, ItemKey: p2, Price: 200, Limit: 2,
			StartUnix: now - 60, EndUnix: now + 600,
		}, 0)
		t.Cleanup(func() {
			_ = rdb.Del(context.Background(),
				fskeys.KeyUser(saleUUID, p1, userUUID),
				fskeys.KeyUser(saleUUID, p2, userUUID),
				fskeys.KeyReservation(orderUUID, p1),
				fskeys.KeyReservation(orderUUID, p2),
				fskeys.KeyOrderReservations(orderUUID),
			)
		})

		_, err := eng.ReserveOrderItems(ctx, orderUUID, userUUID, []ReserveItemRequest{
			{SaleUUID: saleUUID, ItemKey: p1, Quantity: 2},
			{SaleUUID: saleUUID, ItemKey: p2, Quantity: 1},
		})
		assert.ErrorIs(t, err, ErrSoldOut)

		// Item 1 stock and user count must be rolled back completely.
		stock1, err := rdb.Get(ctx, fskeys.KeyStock(saleUUID, p1)).Int()
		require.NoError(t, err)
		assert.Equal(t, 5, stock1)

		user1, err := rdb.Get(ctx, fskeys.KeyUser(saleUUID, p1, userUUID)).Int()
		require.NoError(t, err)
		assert.Equal(t, 0, user1)
	})
}
