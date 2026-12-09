package sqlc

import (
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
)

const (
	FlashSaleStatusScheduled = "scheduled"
	FlashSaleStatusActive    = "active"
	FlashSaleStatusEnded     = "ended"
	FlashSaleStatusCancelled = "cancelled"

	FlashSaleSaleStateSold     = "sold"
	FlashSaleSaleStateReleased = "released"
)

// FlashSale represents a scheduled, active, ended, or cancelled flash-sale campaign.
type FlashSale struct {
	ID        int32     `json:"id"`
	Uuid      uuid.UUID `json:"uuid"`
	Title     string    `json:"title"`
	StartsAt  time.Time `json:"starts_at"`
	EndsAt    time.Time `json:"ends_at"`
	Status    string    `json:"status"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// FlashSaleItem represents a product (or specific variant) enrolled in a flash sale.
type FlashSaleItem struct {
	ID           int32          `json:"id"`
	FlashSaleID  int32          `json:"flash_sale_id"`
	ProductUuid  uuid.UUID      `json:"product_uuid"`
	VariantUuid  *uuid.UUID     `json:"variant_uuid"`
	SalePrice    pgtype.Numeric `json:"sale_price"`
	Quota        int32          `json:"quota"`
	SoldCount    int32          `json:"sold_count"`
	PerUserLimit int32          `json:"per_user_limit"`
}

// FlashSaleSale is the per-order idempotency ledger backing FlashSaleItem.SoldCount.
type FlashSaleSale struct {
	OrderUuid       uuid.UUID `json:"order_uuid"`
	FlashSaleItemID int32     `json:"flash_sale_item_id"`
	Qty             int32     `json:"qty"`
	State           string    `json:"state"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}
