package service_test

import (
	"context"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"goshop/contracts/events"
	catalogsqlc "goshop/services/catalog/internal/db/sqlc"
	catalogdto "goshop/services/catalog/internal/dto"
	catalogservice "goshop/services/catalog/internal/service"
	inventorycontract "goshop/services/inventory/contract"
	fskeys "goshop/shared/pkg/flashsale"
	"goshop/shared/pkg/utils"
)

type fakeFlashSaleRedis struct {
	mu      sync.Mutex
	hashes  map[string]map[string]string
	strings map[string]string
	ttls    map[string]time.Duration
	deleted []string
}

func newFakeFlashSaleRedis() *fakeFlashSaleRedis {
	return &fakeFlashSaleRedis{
		hashes:  make(map[string]map[string]string),
		strings: make(map[string]string),
		ttls:    make(map[string]time.Duration),
	}
}

func (f *fakeFlashSaleRedis) HSet(_ context.Context, key string, values ...any) *redis.IntCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.hashes[key] == nil {
		f.hashes[key] = make(map[string]string)
	}
	if len(values) == 1 {
		if m, ok := values[0].(map[string]any); ok {
			for k, v := range m {
				f.hashes[key][k] = v.(string)
			}
			return redis.NewIntResult(int64(len(m)), nil)
		}
	}
	return redis.NewIntResult(0, nil)
}

func (f *fakeFlashSaleRedis) HGet(_ context.Context, key, field string) *redis.StringCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	if h, ok := f.hashes[key]; ok {
		if v, exists := h[field]; exists {
			return redis.NewStringResult(v, nil)
		}
	}
	return redis.NewStringResult("", redis.Nil)
}

func (f *fakeFlashSaleRedis) Set(_ context.Context, key string, value any, expiration time.Duration) *redis.StatusCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch v := value.(type) {
	case int32:
		f.strings[key] = strconv.Itoa(int(v))
	case int:
		f.strings[key] = strconv.Itoa(v)
	case string:
		f.strings[key] = v
	}
	f.ttls[key] = expiration
	return redis.NewStatusResult("OK", nil)
}

func (f *fakeFlashSaleRedis) Get(_ context.Context, key string) *redis.StringCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	if v, ok := f.strings[key]; ok {
		return redis.NewStringResult(v, nil)
	}
	return redis.NewStringResult("", redis.Nil)
}

func (f *fakeFlashSaleRedis) Del(_ context.Context, keys ...string) *redis.IntCmd {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, k := range keys {
		delete(f.hashes, k)
		delete(f.strings, k)
		f.deleted = append(f.deleted, k)
	}
	return redis.NewIntResult(int64(len(keys)), nil)
}

func (f *fakeFlashSaleRedis) Scan(_ context.Context, _ uint64, _ string, _ int64) *redis.ScanCmd {
	return redis.NewScanCmdResult(nil, 0, nil)
}

type fakeFlashSaleQuerier struct {
	catalogsqlc.Querier
	products      map[uuid.UUID]catalogsqlc.GetProductsByUUIDsRow
	variants      map[uuid.UUID]catalogsqlc.ProductVariant
	sales         map[uuid.UUID]catalogsqlc.FlashSale
	itemsBySale   map[int32][]catalogsqlc.FlashSaleItem
	overlaps      []catalogsqlc.FlashSaleItem
	ledger        map[string]catalogsqlc.FlashSaleSale
	nextSaleID    int32
	nextItemID    int32
	orderCountMap map[int32]int64
}

func newFakeFlashSaleQuerier() *fakeFlashSaleQuerier {
	return &fakeFlashSaleQuerier{
		products:      make(map[uuid.UUID]catalogsqlc.GetProductsByUUIDsRow),
		variants:      make(map[uuid.UUID]catalogsqlc.ProductVariant),
		sales:         make(map[uuid.UUID]catalogsqlc.FlashSale),
		itemsBySale:   make(map[int32][]catalogsqlc.FlashSaleItem),
		ledger:        make(map[string]catalogsqlc.FlashSaleSale),
		orderCountMap: make(map[int32]int64),
		nextSaleID:    1,
		nextItemID:    1,
	}
}

func (q *fakeFlashSaleQuerier) GetProductsByUUIDs(_ context.Context, uuids []uuid.UUID) ([]catalogsqlc.GetProductsByUUIDsRow, error) {
	out := make([]catalogsqlc.GetProductsByUUIDsRow, 0, len(uuids))
	for _, u := range uuids {
		if p, ok := q.products[u]; ok {
			out = append(out, p)
		}
	}
	return out, nil
}

func (q *fakeFlashSaleQuerier) GetVariantsByUUIDs(_ context.Context, uuids []uuid.UUID) ([]catalogsqlc.ProductVariant, error) {
	out := make([]catalogsqlc.ProductVariant, 0, len(uuids))
	for _, u := range uuids {
		if v, ok := q.variants[u]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

func (q *fakeFlashSaleQuerier) FindOverlappingFlashSaleItems(_ context.Context, _ catalogsqlc.FindOverlappingFlashSaleItemsParams) ([]catalogsqlc.FlashSaleItem, error) {
	return q.overlaps, nil
}

func (q *fakeFlashSaleQuerier) CreateFlashSale(_ context.Context, arg catalogsqlc.CreateFlashSaleParams) (catalogsqlc.FlashSale, error) {
	fs := catalogsqlc.FlashSale{
		ID:        q.nextSaleID,
		Uuid:      uuid.New(),
		Title:     arg.Title,
		StartsAt:  arg.StartsAt,
		EndsAt:    arg.EndsAt,
		Status:    arg.Status,
		CreatedAt: time.Now().UTC(),
		UpdatedAt: time.Now().UTC(),
	}
	q.nextSaleID++
	q.sales[fs.Uuid] = fs
	return fs, nil
}

func (q *fakeFlashSaleQuerier) CreateFlashSaleItem(_ context.Context, arg catalogsqlc.CreateFlashSaleItemParams) (catalogsqlc.FlashSaleItem, error) {
	it := catalogsqlc.FlashSaleItem{
		ID:           q.nextItemID,
		FlashSaleID:  arg.FlashSaleID,
		ProductUuid:  arg.ProductUuid,
		VariantUuid:  arg.VariantUuid,
		SalePrice:    arg.SalePrice,
		Quota:        arg.Quota,
		PerUserLimit: arg.PerUserLimit,
	}
	q.nextItemID++
	q.itemsBySale[arg.FlashSaleID] = append(q.itemsBySale[arg.FlashSaleID], it)
	return it, nil
}

func (q *fakeFlashSaleQuerier) GetFlashSaleByUUID(_ context.Context, u uuid.UUID) (catalogsqlc.FlashSale, error) {
	if fs, ok := q.sales[u]; ok {
		return fs, nil
	}
	return catalogsqlc.FlashSale{}, pgx.ErrNoRows
}

func (q *fakeFlashSaleQuerier) GetActiveFlashSale(_ context.Context) (catalogsqlc.FlashSale, error) {
	now := time.Now().UTC()
	for _, fs := range q.sales {
		if (fs.Status == catalogsqlc.FlashSaleStatusActive || fs.Status == catalogsqlc.FlashSaleStatusScheduled) &&
			!fs.StartsAt.After(now) && fs.EndsAt.After(now) {
			return fs, nil
		}
	}
	return catalogsqlc.FlashSale{}, pgx.ErrNoRows
}

func (q *fakeFlashSaleQuerier) ListFlashSaleItemsBySaleID(_ context.Context, saleID int32) ([]catalogsqlc.FlashSaleItem, error) {
	return q.itemsBySale[saleID], nil
}

func (q *fakeFlashSaleQuerier) UpdateFlashSaleStatus(_ context.Context, arg catalogsqlc.UpdateFlashSaleStatusParams) (catalogsqlc.FlashSale, error) {
	fs, ok := q.sales[arg.Uuid]
	if !ok {
		return catalogsqlc.FlashSale{}, pgx.ErrNoRows
	}
	fs.Status = arg.Status
	q.sales[arg.Uuid] = fs
	return fs, nil
}

func (q *fakeFlashSaleQuerier) CountFlashSaleSalesBySaleID(_ context.Context, saleID int32) (int64, error) {
	return q.orderCountMap[saleID], nil
}

func (q *fakeFlashSaleQuerier) DeleteFlashSale(_ context.Context, u uuid.UUID) (int64, error) {
	if _, ok := q.sales[u]; ok {
		delete(q.sales, u)
		return 1, nil
	}
	return 0, nil
}

func (q *fakeFlashSaleQuerier) InsertFlashSaleSaleSold(_ context.Context, arg catalogsqlc.InsertFlashSaleSaleSoldParams) (catalogsqlc.FlashSaleSale, error) {
	key := arg.OrderUuid.String() + ":" + strconv.Itoa(int(arg.FlashSaleItemID))
	if _, exists := q.ledger[key]; exists {
		return catalogsqlc.FlashSaleSale{}, pgx.ErrNoRows
	}
	row := catalogsqlc.FlashSaleSale{
		OrderUuid:       arg.OrderUuid,
		FlashSaleItemID: arg.FlashSaleItemID,
		Qty:             arg.Qty,
		State:           catalogsqlc.FlashSaleSaleStateSold,
	}
	q.ledger[key] = row
	return row, nil
}

func (q *fakeFlashSaleQuerier) ReleaseFlashSaleSale(_ context.Context, arg catalogsqlc.ReleaseFlashSaleSaleParams) (catalogsqlc.FlashSaleSale, error) {
	key := arg.OrderUuid.String() + ":" + strconv.Itoa(int(arg.FlashSaleItemID))
	row, exists := q.ledger[key]
	if !exists || row.State != catalogsqlc.FlashSaleSaleStateSold {
		return catalogsqlc.FlashSaleSale{}, pgx.ErrNoRows
	}
	row.State = catalogsqlc.FlashSaleSaleStateReleased
	q.ledger[key] = row
	return row, nil
}

func (q *fakeFlashSaleQuerier) IncrementFlashSaleItemSoldCount(_ context.Context, arg catalogsqlc.AdjustFlashSaleItemSoldCountParams) error {
	for saleID, items := range q.itemsBySale {
		for i := range items {
			if items[i].ID == arg.ID {
				items[i].SoldCount += arg.Delta
				q.itemsBySale[saleID] = items
				return nil
			}
		}
	}
	return nil
}

func (q *fakeFlashSaleQuerier) DecrementFlashSaleItemSoldCount(_ context.Context, arg catalogsqlc.AdjustFlashSaleItemSoldCountParams) error {
	for saleID, items := range q.itemsBySale {
		for i := range items {
			if items[i].ID == arg.ID {
				items[i].SoldCount -= arg.Delta
				if items[i].SoldCount < 0 {
					items[i].SoldCount = 0
				}
				q.itemsBySale[saleID] = items
				return nil
			}
		}
	}
	return nil
}

func (q *fakeFlashSaleQuerier) ListFlashSaleItemSoldSumsBySaleID(_ context.Context, saleID int32) ([]catalogsqlc.FlashSaleItem, error) {
	items := q.itemsBySale[saleID]
	out := make([]catalogsqlc.FlashSaleItem, len(items))
	copy(out, items)
	for i := range out {
		var sold int32
		for _, l := range q.ledger {
			if l.FlashSaleItemID == out[i].ID && l.State == catalogsqlc.FlashSaleSaleStateSold {
				sold += l.Qty
			}
		}
		out[i].SoldCount = sold
	}
	return out, nil
}

type fakeInvClient struct {
	inventorycontract.InventoryClient
	stock map[string]int32
}

func (f *fakeInvClient) GetStock(_ context.Context, uuids []string, _ []int32) ([]inventorycontract.StockItemInfo, error) {
	out := make([]inventorycontract.StockItemInfo, 0, len(uuids))
	for _, u := range uuids {
		out = append(out, inventorycontract.StockItemInfo{
			ProductUUID:       u,
			AvailableQuantity: f.stock[u],
		})
	}
	return out, nil
}

func TestFlashSaleService_CreateWarmCancelResyncAndLedger(t *testing.T) {
	ctx := context.Background()
	q := newFakeFlashSaleQuerier()
	rdb := newFakeFlashSaleRedis()

	prodUUID := uuid.New()
	q.products[prodUUID] = catalogsqlc.GetProductsByUUIDsRow{
		ProductID:    1,
		ProductUuid:  prodUUID,
		ProductName:  "Gaming Mouse",
		ProductSlug:  "gaming-mouse",
		ProductPrice: utils.FloatToNumeric(1000000),
	}
	inv := &fakeInvClient{stock: map[string]int32{prodUUID.String(): 20}}
	svc := catalogservice.NewFlashSaleService(q, nil, inv, rdb)

	now := time.Now().UTC()

	// 1. Quota exceeding inventory -> 400
	_, err := svc.CreateFlashSale(ctx, catalogdto.CreateFlashSaleInput{
		Title:    "Over Quota",
		StartsAt: now.Add(-1 * time.Minute),
		EndsAt:   now.Add(1 * time.Hour),
		Items:    []catalogdto.FlashSaleItemInput{{ProductUUID: prodUUID.String(), SalePrice: 700000, Quota: 25, PerUserLimit: 1}},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds available stock")

	// 2. Valid active campaign -> created + Redis warmed with TTL=0
	created, err := svc.CreateFlashSale(ctx, catalogdto.CreateFlashSaleInput{
		Title:    "Midnight Flash",
		StartsAt: now.Add(-1 * time.Minute),
		EndsAt:   now.Add(1 * time.Hour),
		Items:    []catalogdto.FlashSaleItemInput{{ProductUUID: prodUUID.String(), SalePrice: 699000, Quota: 10, PerUserLimit: 2}},
	})
	require.NoError(t, err)
	assert.Equal(t, catalogsqlc.FlashSaleStatusActive, created.Status)
	stockKey := fskeys.KeyStock(created.UUID, prodUUID.String())
	assert.Equal(t, "10", rdb.strings[stockKey])
	assert.Equal(t, time.Duration(0), rdb.ttls[stockKey], "fs:stock must have no EXPIRE")

	// 3. GetActiveFlashSale reads live remaining from Redis
	rdb.strings[stockKey] = "7"
	active, err := svc.GetActiveFlashSale(ctx)
	require.NoError(t, err)
	require.NotNil(t, active)
	require.Len(t, active.Items, 1)
	assert.Equal(t, int32(7), active.Items[0].Remaining)

	// 4. Idempotent order.created & order.cancelled ledger updates
	orderUUID := uuid.New()
	fsUUIDStr := created.UUID
	createdEvt := events.OrderCreatedEvent{
		OrderUUID: orderUUID.String(),
		Items: []events.OrderCreatedItem{
			{ProductUUID: prodUUID.String(), FlashSaleUUID: &fsUUIDStr, Quantity: 2},
		},
	}
	require.NoError(t, svc.ApplyOrderCreated(ctx, createdEvt))
	require.NoError(t, svc.ApplyOrderCreated(ctx, createdEvt)) // duplicate replay -> no-op
	assert.Equal(t, int32(2), q.itemsBySale[1][0].SoldCount)

	// Resync rebuilds Redis stock = quota(10) - sold(2) = 8
	_, err = svc.ResyncFlashSaleRedis(ctx, uuid.MustParse(created.UUID))
	require.NoError(t, err)
	assert.Equal(t, "8", rdb.strings[stockKey])

	cancelEvt := events.OrderCancelledEvent{
		OrderUUID: orderUUID.String(),
		Items: []events.OrderCancelledItem{
			{ProductUUID: prodUUID.String(), FlashSaleUUID: &fsUUIDStr, Quantity: 2},
		},
	}
	require.NoError(t, svc.ApplyOrderCancelled(ctx, cancelEvt))
	require.NoError(t, svc.ApplyOrderCancelled(ctx, cancelEvt)) // duplicate replay -> no-op
	assert.Equal(t, int32(0), q.itemsBySale[1][0].SoldCount)

	// 5. Delete rejected when active / has orders
	q.orderCountMap[1] = 1
	err = svc.DeleteFlashSale(ctx, uuid.MustParse(created.UUID))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Campaign has orders; cancel it instead")

	// 6. Cancel purges fs:item ONLY, keeps fs:stock intact for in-flight releases
	cancelAction := "cancel"
	cancelled, err := svc.UpdateFlashSale(ctx, uuid.MustParse(created.UUID), catalogdto.UpdateFlashSaleInput{Action: &cancelAction})
	require.NoError(t, err)
	assert.Equal(t, catalogsqlc.FlashSaleStatusCancelled, cancelled.Status)
	_, itemMetaStillExists := rdb.hashes[fskeys.KeyItem(prodUUID.String(), "")]
	assert.False(t, itemMetaStillExists, "fs:item must be purged on cancel")
	_, stockStillExists := rdb.strings[stockKey]
	assert.True(t, stockStillExists, "fs:stock must stay intact on cancel so pending orders release cleanly")
}

func TestFlashSaleService_RejectsDuplicateAndMixedScopeItems(t *testing.T) {
	ctx := context.Background()
	q := newFakeFlashSaleQuerier()
	rdb := newFakeFlashSaleRedis()

	prodUUID := uuid.New()
	varUUID := uuid.New()
	varStr := varUUID.String()
	q.products[prodUUID] = catalogsqlc.GetProductsByUUIDsRow{
		ProductID:    1,
		ProductUuid:  prodUUID,
		ProductName:  "Mechanical Keyboard",
		ProductSlug:  "mechanical-keyboard",
		ProductPrice: utils.FloatToNumeric(1500000),
	}
	q.variants[varUUID] = catalogsqlc.ProductVariant{
		VariantID:   10,
		VariantUuid: varUUID,
		ProductID:   1,
	}
	inv := &fakeInvClient{stock: map[string]int32{prodUUID.String(): 50}}
	svc := catalogservice.NewFlashSaleService(q, nil, inv, rdb)
	now := time.Now().UTC()

	// Exact duplicate (same product, both product-wide)
	_, err := svc.CreateFlashSale(ctx, catalogdto.CreateFlashSaleInput{
		Title:    "Dup Exact",
		StartsAt: now.Add(10 * time.Minute),
		EndsAt:   now.Add(2 * time.Hour),
		Items: []catalogdto.FlashSaleItemInput{
			{ProductUUID: prodUUID.String(), SalePrice: 1000000, Quota: 5, PerUserLimit: 1},
			{ProductUUID: prodUUID.String(), SalePrice: 900000, Quota: 5, PerUserLimit: 1},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Duplicate flash sale item")

	// Mixed scope: product-wide + specific variant of the same product
	_, err = svc.CreateFlashSale(ctx, catalogdto.CreateFlashSaleInput{
		Title:    "Mixed Scope Wide First",
		StartsAt: now.Add(10 * time.Minute),
		EndsAt:   now.Add(2 * time.Hour),
		Items: []catalogdto.FlashSaleItemInput{
			{ProductUUID: prodUUID.String(), SalePrice: 1000000, Quota: 5, PerUserLimit: 1},
			{ProductUUID: prodUUID.String(), VariantUUID: &varStr, SalePrice: 950000, Quota: 5, PerUserLimit: 1},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cannot combine a product-wide item with variant-specific items")

	// Mixed scope reversed: specific variant first, product-wide second
	_, err = svc.CreateFlashSale(ctx, catalogdto.CreateFlashSaleInput{
		Title:    "Mixed Scope Variant First",
		StartsAt: now.Add(10 * time.Minute),
		EndsAt:   now.Add(2 * time.Hour),
		Items: []catalogdto.FlashSaleItemInput{
			{ProductUUID: prodUUID.String(), VariantUUID: &varStr, SalePrice: 950000, Quota: 5, PerUserLimit: 1},
			{ProductUUID: prodUUID.String(), SalePrice: 1000000, Quota: 5, PerUserLimit: 1},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "Cannot combine a product-wide item with variant-specific items")
}

func TestFlashSaleService_PurgeDoesNotClobberNewerCampaignMeta(t *testing.T) {
	ctx := context.Background()
	q := newFakeFlashSaleQuerier()
	rdb := newFakeFlashSaleRedis()

	prodUUID := uuid.New()
	q.products[prodUUID] = catalogsqlc.GetProductsByUUIDsRow{
		ProductID:    1,
		ProductUuid:  prodUUID,
		ProductName:  "iPhone 16 Pro Max",
		ProductSlug:  "iphone-16-pro-max",
		ProductPrice: utils.FloatToNumeric(34990000),
	}
	inv := &fakeInvClient{stock: map[string]int32{prodUUID.String(): 50}}
	svc := catalogservice.NewFlashSaleService(q, nil, inv, rdb)
	now := time.Now().UTC()

	older, err := svc.CreateFlashSale(ctx, catalogdto.CreateFlashSaleInput{
		Title:    "Older Campaign",
		StartsAt: now.Add(-1 * time.Minute),
		EndsAt:   now.Add(1 * time.Hour),
		Items:    []catalogdto.FlashSaleItemInput{{ProductUUID: prodUUID.String(), SalePrice: 17495000, Quota: 10, PerUserLimit: 1}},
	})
	require.NoError(t, err)

	// Simulate a newer active campaign taking ownership of fs:item:<prodUUID>.
	newerSaleUUID := uuid.New().String()
	itemKey := fskeys.KeyItem(prodUUID.String(), "")
	rdb.hashes[itemKey]["sale_uuid"] = newerSaleUUID

	// Cancelling/purging the older campaign must not delete the newer campaign's fs:item hash.
	cancelAction := "cancel"
	_, err = svc.UpdateFlashSale(ctx, uuid.MustParse(older.UUID), catalogdto.UpdateFlashSaleInput{Action: &cancelAction})
	require.NoError(t, err)

	got, exists := rdb.hashes[itemKey]
	require.True(t, exists, "fs:item owned by a newer campaign must not be deleted by an older campaign purge")
	assert.Equal(t, newerSaleUUID, got["sale_uuid"])
}
