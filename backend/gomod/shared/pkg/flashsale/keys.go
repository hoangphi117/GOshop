package flashsale

import (
	"fmt"
	"strconv"
	"strings"
)

// ItemMeta represents the Redis hash stored at fs:item:{product_uuid}[:{variant_uuid}].
// No EXPIRE is placed on active fs:* keys; under volatile-lru they stay eviction-immune
// and are purged explicitly by the catalog ticker after ends_at + 24h.
type ItemMeta struct {
	SaleUUID  string
	ItemKey   string
	Price     float64
	Limit     int32
	StartUnix int64
	EndUnix   int64
}

// ItemKey builds the canonical identifier stored inside fs:item HASH and embedded
// in stock/user/reservation keys:
//   - product-wide sale (variantUUID empty): "{product_uuid}"
//   - variant-scoped sale: "{product_uuid}:{variant_uuid}"
func ItemKey(productUUID, variantUUID string) string {
	p := strings.TrimSpace(productUUID)
	v := strings.TrimSpace(variantUUID)
	if v == "" {
		return p
	}
	return p + ":" + v
}

// KeyItem returns the Redis HASH key holding flash-sale metadata for a product or variant.
func KeyItem(productUUID, variantUUID string) string {
	return "fs:item:" + ItemKey(productUUID, variantUUID)
}

// KeyItemByItemKey returns the Redis HASH key directly from a canonical item_key.
func KeyItemByItemKey(itemKey string) string {
	return "fs:item:" + strings.TrimSpace(itemKey)
}

// KeyStock returns the Redis STRING key holding remaining flash-sale slots.
func KeyStock(saleUUID, itemKey string) string {
	return "fs:stock:" + strings.TrimSpace(saleUUID) + ":" + strings.TrimSpace(itemKey)
}

// KeyUser returns the Redis STRING key holding quantity currently reserved by a user.
func KeyUser(saleUUID, itemKey, userUUID string) string {
	return "fs:user:" + strings.TrimSpace(saleUUID) + ":" + strings.TrimSpace(itemKey) + ":" + strings.TrimSpace(userUUID)
}

// KeyReservation returns the per-item Redis HASH key recording an order's reservation.
func KeyReservation(orderUUID, itemKey string) string {
	return "fs:resv:" + strings.TrimSpace(orderUUID) + ":" + strings.TrimSpace(itemKey)
}

// KeyOrderReservations returns the Redis SET key listing every item_key reserved by orderUUID.
func KeyOrderReservations(orderUUID string) string {
	return "fs:order_resvs:" + strings.TrimSpace(orderUUID)
}

// ToRedisHash serializes ItemMeta into the exact field layout expected by reserve_flash_sale.lua.
func (m ItemMeta) ToRedisHash() map[string]any {
	return map[string]any{
		"sale_uuid": m.SaleUUID,
		"item_key":  m.ItemKey,
		"price":     strconv.FormatFloat(m.Price, 'f', 2, 64),
		"limit":     strconv.FormatInt(int64(m.Limit), 10),
		"start":     strconv.FormatInt(m.StartUnix, 10),
		"end":       strconv.FormatInt(m.EndUnix, 10),
	}
}

// ParseItemMeta parses a Redis HGETALL map into ItemMeta.
func ParseItemMeta(fields map[string]string) (ItemMeta, error) {
	if len(fields) == 0 {
		return ItemMeta{}, fmt.Errorf("empty flash sale item hash")
	}
	saleUUID := strings.TrimSpace(fields["sale_uuid"])
	itemKey := strings.TrimSpace(fields["item_key"])
	if saleUUID == "" || itemKey == "" {
		return ItemMeta{}, fmt.Errorf("flash sale item hash missing sale_uuid or item_key")
	}
	price, err := strconv.ParseFloat(strings.TrimSpace(fields["price"]), 64)
	if err != nil || price <= 0 {
		return ItemMeta{}, fmt.Errorf("invalid flash sale price %q: %w", fields["price"], err)
	}
	limit64, err := strconv.ParseInt(strings.TrimSpace(fields["limit"]), 10, 32)
	if err != nil || limit64 <= 0 {
		return ItemMeta{}, fmt.Errorf("invalid flash sale limit %q: %w", fields["limit"], err)
	}
	startUnix, err := strconv.ParseInt(strings.TrimSpace(fields["start"]), 10, 64)
	if err != nil {
		return ItemMeta{}, fmt.Errorf("invalid flash sale start %q: %w", fields["start"], err)
	}
	endUnix, err := strconv.ParseInt(strings.TrimSpace(fields["end"]), 10, 64)
	if err != nil || endUnix <= startUnix {
		return ItemMeta{}, fmt.Errorf("invalid flash sale end %q (start=%d)", fields["end"], startUnix)
	}
	return ItemMeta{
		SaleUUID:  saleUUID,
		ItemKey:   itemKey,
		Price:     price,
		Limit:     int32(limit64),
		StartUnix: startUnix,
		EndUnix:   endUnix,
	}, nil
}
