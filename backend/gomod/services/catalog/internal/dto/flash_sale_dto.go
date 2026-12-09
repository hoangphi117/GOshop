package dto

import "time"

type ActiveFlashSaleItemDTO struct {
	ProductUUID   string  `json:"product_uuid"`
	VariantUUID   *string `json:"variant_uuid,omitempty"`
	ProductName   string  `json:"product_name"`
	Slug          string  `json:"slug"`
	ImageURL      string  `json:"image_url,omitempty"`
	OriginalPrice float64 `json:"original_price"`
	SalePrice     float64 `json:"sale_price"`
	Quota         int32   `json:"quota"`
	SoldCount     int32   `json:"sold_count"`
	Remaining     int32   `json:"remaining"`
	PerUserLimit  int32   `json:"per_user_limit"`
}

type ActiveFlashSaleDTO struct {
	UUID       string                   `json:"uuid"`
	Title      string                   `json:"title"`
	StartsAt   time.Time                `json:"starts_at"`
	EndsAt     time.Time                `json:"ends_at"`
	ServerTime time.Time                `json:"server_time"`
	Items      []ActiveFlashSaleItemDTO `json:"items"`
}

type FlashSaleDTO struct {
	UUID      string                   `json:"uuid"`
	Title     string                   `json:"title"`
	StartsAt  time.Time                `json:"starts_at"`
	EndsAt    time.Time                `json:"ends_at"`
	Status    string                   `json:"status"`
	CreatedAt time.Time                `json:"created_at"`
	UpdatedAt time.Time                `json:"updated_at"`
	Items     []ActiveFlashSaleItemDTO `json:"items"`
}

type FlashSaleItemInput struct {
	ProductUUID  string  `json:"product_uuid" binding:"required,uuid"`
	VariantUUID  *string `json:"variant_uuid,omitempty" binding:"omitempty,uuid"`
	SalePrice    float64 `json:"sale_price" binding:"required,gt=0"`
	Quota        int32   `json:"quota" binding:"required,gt=0"`
	PerUserLimit int32   `json:"per_user_limit,omitempty" binding:"omitempty,gte=1"`
}

type CreateFlashSaleInput struct {
	Title    string               `json:"title" binding:"required,min=2,max=200"`
	StartsAt time.Time            `json:"starts_at" binding:"required"`
	EndsAt   time.Time            `json:"ends_at" binding:"required"`
	Items    []FlashSaleItemInput `json:"items" binding:"required,min=1,dive"`
}

type UpdateFlashSaleInput struct {
	Title    *string               `json:"title,omitempty" binding:"omitempty,min=2,max=200"`
	StartsAt *time.Time            `json:"starts_at,omitempty"`
	EndsAt   *time.Time            `json:"ends_at,omitempty"`
	Action   *string               `json:"action,omitempty" binding:"omitempty,oneof=cancel"`
	Items    *[]FlashSaleItemInput `json:"items,omitempty" binding:"omitempty,min=1,dive"`
}

type ListFlashSalesQuery struct {
	Status string `form:"status" binding:"omitempty,oneof=scheduled active ended cancelled"`
	Page   int32  `form:"page" binding:"omitempty,gte=1"`
	Limit  int32  `form:"limit" binding:"omitempty,gte=1,lte=100"`
}
