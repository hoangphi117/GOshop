package dto

import (
	"time"

	ordersqlc "goshop/services/order/internal/db/sqlc"
	"goshop/shared/pkg/utils"

	"github.com/google/uuid"
)

type OrderDTO struct {
	UUID             string         `json:"uuid"`
	OrderNumber      string         `json:"order_number"`
	UserUUID         string         `json:"user_uuid,omitempty"`
	UserName         string         `json:"user_name,omitempty"`
	ShippingName     string         `json:"shipping_name"`
	ShippingPhone    string         `json:"shipping_phone"`
	ShippingAddress  string         `json:"shipping_address"`
	CouponCode       *string        `json:"coupon_code,omitempty"`
	SubtotalAmount   float64        `json:"subtotal_amount,omitempty"`
	DiscountAmount   float64        `json:"discount_amount,omitempty"`
	ShippingFee      float64        `json:"shipping_fee,omitempty"`
	TotalAmount      float64        `json:"total_amount"`
	RefundedAmount   float64        `json:"refunded_amount"`
	PaymentMethod    string         `json:"payment_method"`
	PaymentStatus    string         `json:"payment_status"`
	Note             string         `json:"note,omitempty"`
	Status           string         `json:"status"`
	ShippingProvider *string        `json:"shipping_provider,omitempty"`
	ShippingCode     *string        `json:"shipping_code,omitempty"`
	ExpectedDelivery *string        `json:"expected_delivery,omitempty"`
	Items            []OrderItemDTO `json:"items"`
	CreatedAt        string         `json:"created_at"`
}

type OrderItemDTO struct {
	UUID          string  `json:"uuid"`
	ProductUUID   string  `json:"product_uuid"`
	ProductName   string  `json:"product_name"`
	ProductSlug   string  `json:"product_slug,omitempty"`
	ImageURL      string  `json:"image_url,omitempty"`
	Price         float64 `json:"price"`
	Quantity      int32   `json:"quantity"`
	Subtotal      float64 `json:"subtotal"`
	VariantUUID   *string `json:"variant_uuid,omitempty"`
	VariantTitle  *string `json:"variant_title,omitempty"`
	FlashSaleUUID *string `json:"flash_sale_uuid,omitempty"`
}

type CreateOrderInput struct {
	IdempotencyKey   string                 `json:"idempotency_key" binding:"omitempty,max=100"`
	Items            []CreateOrderItemInput `json:"items" binding:"required,min=1,dive"`
	ShippingName     string                 `json:"shipping_name" binding:"required,min=2,max=100"`
	ShippingPhone    string                 `json:"shipping_phone" binding:"required,min=9,max=20"`
	ShippingAddress  string                 `json:"shipping_address" binding:"required,min=5"`
	ShippingFee      float64                `json:"shipping_fee" binding:"required,gte=0"`
	PaymentMethod    int32                  `json:"payment_method" binding:"required,oneof=1 2 3"`
	Note             string                 `json:"note" binding:"omitempty,max=500"`
	CouponCode       *string                `json:"coupon_code" binding:"omitempty,min=2,max=50"`
	DistrictID       *int                   `json:"district_id,omitempty"`
	WardCode         *string                `json:"ward_code,omitempty"`
	ShippingProvider *string                `json:"shipping_provider,omitempty"`
}

type OrderSummaryDTO struct {
	UUID            string         `json:"uuid"`
	OrderNumber     string         `json:"order_number"`
	ShippingName    string         `json:"shipping_name"`
	ShippingPhone   string         `json:"shipping_phone"`
	ShippingAddress string         `json:"shipping_address"`
	Note            *string        `json:"note,omitempty"`
	CouponCode      *string        `json:"coupon_code,omitempty"`
	SubtotalAmount  float64        `json:"subtotal_amount,omitempty"`
	DiscountAmount  float64        `json:"discount_amount,omitempty"`
	ShippingFee     float64        `json:"shipping_fee,omitempty"`
	TotalAmount     float64        `json:"total_amount"`
	RefundedAmount  float64        `json:"refunded_amount"`
	PaymentMethod   string         `json:"payment_method"`
	PaymentStatus   string         `json:"payment_status"`
	Status          string         `json:"status"`
	Items           []OrderItemDTO `json:"items,omitempty"`
	CreatedAt       string         `json:"created_at"`
}

type SyncTrackingResponseDTO struct {
	OrderUUID        string             `json:"order_uuid"`
	OrderNumber      string             `json:"order_number"`
	ShippingCode     string             `json:"shipping_code"`
	ShippingProvider string             `json:"shipping_provider"`
	CurrentStatus    string             `json:"current_status"`
	StatusText       string             `json:"status_text"`
	IsDelivered      bool               `json:"is_delivered"`
	LastSyncAt       time.Time          `json:"last_sync_at"`
	Timeline         []TrackingEventDTO `json:"timeline"`
	Message          string             `json:"message"`
}

type SyncActiveShippingStatsDTO struct {
	ScannedCount   int       `json:"scanned_count"`
	SyncedCount    int       `json:"synced_count"`
	DeliveredCount int       `json:"delivered_count"`
	FailedCount    int       `json:"failed_count"`
	SyncedAt       time.Time `json:"synced_at"`
}

type GetOrdersParam struct {
	Search  string `form:"search" binding:"omitempty,min=2,max=50"`
	Page    int32  `form:"page" binding:"omitempty,gte=1"`
	Limit   int32  `form:"limit" binding:"omitempty,gte=1,lte=100"`
	OrderBy string `form:"order_by" binding:"omitempty,oneof=order_created_at order_total_amount"`
	Sort    string `form:"sort" binding:"omitempty,oneof=asc desc"`
	Status  int32  `form:"status" binding:"omitempty,oneof=1 2 3 4 5 6"`
}

type GetOrderByUUIDParam struct {
	UUID string `uri:"uuid" binding:"required,uuid"`
}

type UpdateOrderStatusInput struct {
	Status int32 `json:"status" binding:"required,oneof=1 2 3 4 5 6"`
}

type UpdateOrderPaymentStatusInput struct {
	PaymentStatus  int32    `json:"payment_status" binding:"required,oneof=2 3 4"`
	RefundAmount   *float64 `json:"refund_amount" binding:"omitempty,gt=0"`
	TransactionRef *string  `json:"transaction_ref" binding:"omitempty,max=100"`
	Note           *string  `json:"note" binding:"omitempty,max=500"`
}

type UpdateOrderShippingInfoInput struct {
	ShippingName    *string `json:"shipping_name" binding:"omitempty,min=2,max=100"`
	ShippingPhone   *string `json:"shipping_phone" binding:"omitempty,min=9,max=20"`
	ShippingAddress *string `json:"shipping_address" binding:"omitempty,min=5"`
	Note            *string `json:"note" binding:"omitempty,max=500"`
}

type CreateOrderItemInput struct {
	ProductUUID string  `json:"product_uuid" binding:"required,uuid"`
	Quantity    int32   `json:"quantity" binding:"required,gte=1,lte=99"`
	VariantUUID *string `json:"variant_uuid,omitempty" binding:"omitempty,uuid"`
}

func MapToOrderItemRowDTO(item ordersqlc.GetOrderItemsByOrderIDRow) OrderItemDTO {
	imageURL := ""
	if item.ProductImageUrl != nil {
		imageURL = *item.ProductImageUrl
	}

	var variantUUID *string
	if item.OrderItemVariantUuid != nil {
		u := item.OrderItemVariantUuid.String()
		variantUUID = &u
	}
	var flashSaleUUID *string
	if item.OrderItemFlashSaleUuid != nil {
		u := item.OrderItemFlashSaleUuid.String()
		flashSaleUUID = &u
	}

	return OrderItemDTO{
		UUID:          item.OrderItemUuid.String(),
		ProductUUID:   item.ProductUuid.String(),
		ProductName:   item.OrderItemProductName,
		ProductSlug:   item.ProductSlug,
		ImageURL:      imageURL,
		Price:         utils.NumericToFloat(item.OrderItemPrice),
		Quantity:      item.OrderItemQuantity,
		Subtotal:      utils.NumericToFloat(item.OrderItemSubtotal),
		VariantUUID:   variantUUID,
		VariantTitle:  item.OrderItemVariantTitle,
		FlashSaleUUID: flashSaleUUID,
	}
}

var vnLocation = time.FixedZone("Asia/Ho_Chi_Minh", 7*3600)

func formatVNTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.In(vnLocation).Format("2006-01-02 15:04:05")
}

func MapGetOrderByUUIDRowToOrderDTO(order ordersqlc.GetOrderByUUIDRow, items []ordersqlc.GetOrderItemsByOrderIDRow) OrderDTO {
	itemsDTO := make([]OrderItemDTO, len(items))
	for i, item := range items {
		itemsDTO[i] = MapToOrderItemRowDTO(item)
	}
	note := ""
	if order.OrderNote != nil {
		note = *order.OrderNote
	}
	var expectedDelivery *string
	if order.OrderExpectedDelivery.Valid {
		formatted := formatVNTime(order.OrderExpectedDelivery.Time)
		expectedDelivery = &formatted
	}
	return OrderDTO{
		UUID:             order.OrderUuid.String(),
		OrderNumber:      order.OrderNumber,
		UserUUID:         order.UserUuid.String(),
		UserName:         order.UserFullname,
		ShippingName:     order.OrderShippingName,
		ShippingPhone:    order.OrderShippingPhone,
		ShippingAddress:  order.OrderShippingAddress,
		CouponCode:       order.OrderCouponCode,
		SubtotalAmount:   utils.NumericToFloat(order.OrderSubtotalAmount),
		DiscountAmount:   utils.NumericToFloat(order.OrderDiscountAmount),
		ShippingFee:      utils.NumericToFloat(order.OrderShippingFee),
		TotalAmount:      utils.NumericToFloat(order.OrderTotalAmount),
		RefundedAmount:   utils.NumericToFloat(order.OrderRefundedAmount),
		PaymentMethod:    MapPaymentMethodToString(order.OrderPaymentMethod),
		PaymentStatus:    MapPaymentStatusToString(order.OrderPaymentStatus),
		Note:             note,
		Status:           MapOrderStatusToString(order.OrderStatus),
		ShippingProvider: order.OrderShippingProvider,
		ShippingCode:     order.OrderShippingCode,
		ExpectedDelivery: expectedDelivery,
		Items:            itemsDTO,
		CreatedAt:        formatVNTime(order.OrderCreatedAt),
	}
}

func MapToOrderDTO(order ordersqlc.Order, items []ordersqlc.GetOrderItemsByOrderIDRow) OrderDTO {
	itemsDTO := make([]OrderItemDTO, len(items))
	for i, item := range items {
		itemsDTO[i] = MapToOrderItemRowDTO(item)
	}
	note := ""
	if order.OrderNote != nil {
		note = *order.OrderNote
	}
	var expectedDelivery *string
	if order.OrderExpectedDelivery.Valid {
		formatted := formatVNTime(order.OrderExpectedDelivery.Time)
		expectedDelivery = &formatted
	}
	return OrderDTO{
		UUID:             order.OrderUuid.String(),
		OrderNumber:      order.OrderNumber,
		ShippingName:     order.OrderShippingName,
		ShippingPhone:    order.OrderShippingPhone,
		ShippingAddress:  order.OrderShippingAddress,
		ShippingFee:      utils.NumericToFloat(order.OrderShippingFee),
		CouponCode:       order.OrderCouponCode,
		SubtotalAmount:   utils.NumericToFloat(order.OrderSubtotalAmount),
		DiscountAmount:   utils.NumericToFloat(order.OrderDiscountAmount),
		TotalAmount:      utils.NumericToFloat(order.OrderTotalAmount),
		RefundedAmount:   utils.NumericToFloat(order.OrderRefundedAmount),
		PaymentMethod:    MapPaymentMethodToString(order.OrderPaymentMethod),
		PaymentStatus:    MapPaymentStatusToString(order.OrderPaymentStatus),
		Note:             note,
		Status:           MapOrderStatusToString(order.OrderStatus),
		ShippingProvider: order.OrderShippingProvider,
		ShippingCode:     order.OrderShippingCode,
		ExpectedDelivery: expectedDelivery,
		Items:            itemsDTO,
		CreatedAt:        formatVNTime(order.OrderCreatedAt),
	}
}

func MapToOrderSummaryDTO(order ordersqlc.Order) OrderSummaryDTO {
	return OrderSummaryDTO{
		UUID:            order.OrderUuid.String(),
		OrderNumber:     order.OrderNumber,
		ShippingName:    order.OrderShippingName,
		ShippingPhone:   order.OrderShippingPhone,
		ShippingAddress: order.OrderShippingAddress,
		Note:            order.OrderNote,
		CouponCode:      order.OrderCouponCode,
		SubtotalAmount:  utils.NumericToFloat(order.OrderSubtotalAmount),
		DiscountAmount:  utils.NumericToFloat(order.OrderDiscountAmount),
		ShippingFee:     utils.NumericToFloat(order.OrderShippingFee),
		TotalAmount:     utils.NumericToFloat(order.OrderTotalAmount),
		RefundedAmount:  utils.NumericToFloat(order.OrderRefundedAmount),
		PaymentMethod:   MapPaymentMethodToString(order.OrderPaymentMethod),
		PaymentStatus:   MapPaymentStatusToString(order.OrderPaymentStatus),
		Status:          MapOrderStatusToString(order.OrderStatus),
		CreatedAt:       formatVNTime(order.OrderCreatedAt),
	}
}

func (input *UpdateOrderStatusInput) MapUpdateStatusInputToModel(orderUUID uuid.UUID) ordersqlc.UpdateOrderStatusParams {
	return ordersqlc.UpdateOrderStatusParams{
		OrderUuid:   orderUUID,
		OrderStatus: input.Status,
	}
}

func (input *UpdateOrderPaymentStatusInput) MapUpdatePaymentStatusInputToModel(orderUUID uuid.UUID) ordersqlc.UpdateOrderPaymentStatusParams {
	return ordersqlc.UpdateOrderPaymentStatusParams{
		OrderUuid:     orderUUID,
		PaymentStatus: input.PaymentStatus,
	}
}

func (input *UpdateOrderShippingInfoInput) MapUpdateShippingInputToModel(uuid uuid.UUID) ordersqlc.UpdateOrderShippingInfoParams {
	return ordersqlc.UpdateOrderShippingInfoParams{
		OrderShippingName:    input.ShippingName,
		OrderShippingPhone:   input.ShippingPhone,
		OrderShippingAddress: input.ShippingAddress,
		OrderNote:            input.Note,
		OrderUuid:            uuid,
	}
}

func MapOrderStatusToString(status int32) string {
	switch status {
	case 1:
		return "Pending"
	case 2:
		return "Confirmed"
	case 3:
		return "Shipped"
	case 4:
		return "Delivered"
	case 5:
		return "Cancelled"
	case 6:
		return "Returned"
	default:
		return "Unknown"
	}
}
func MapPaymentMethodToString(method int32) string {
	switch method {
	case 1:
		return "COD"
	case 2:
		return "Bank Transfer"
	case 3:
		return "E-Wallet"
	default:
		return "Unknown"
	}
}

func MapPaymentStatusToString(status int32) string {
	switch status {
	case 1:
		return "Unpaid"
	case 2:
		return "Paid"
	case 3:
		return "Partially Refunded"
	case 4:
		return "Refunded"
	default:
		return "Unknown"
	}
}

func MapOrderStatusToVietnamese(status int32) string {
	return MapOrderStatusToString(status)
}

type ConfirmDeliveryResponseDTO struct {
	OrderUUID         string     `json:"order_uuid"`
	OrderNumber       string     `json:"order_number"`
	OrderStatus       int32      `json:"order_status"`
	StatusName        string     `json:"status_name"`
	StatusText        string     `json:"status_text"`
	PaymentMethod     string     `json:"payment_method"`
	PaymentStatus     int32      `json:"payment_status"`
	PaymentStatusName string     `json:"payment_status_name"`
	DeliveredAt       *time.Time `json:"delivered_at"`
	Message           string     `json:"message"`
}

type PaymentTransactionDTO struct {
	UUID          string   `json:"uuid"`
	OrderUUID     string   `json:"order_uuid"`
	Provider      string   `json:"provider"`
	ProviderTxnID *string  `json:"provider_txn_id,omitempty"`
	Amount        float64  `json:"amount"`
	Currency      string   `json:"currency"`
	Status        string   `json:"status"`
	RefundOf      *string  `json:"refund_of,omitempty"`
	RefundAmount  *float64 `json:"refund_amount,omitempty"`
	PaidAt        *string  `json:"paid_at,omitempty"`
}

type RefundPaymentInput struct {
	OrderUUID string  `json:"order_uuid" binding:"required,uuid"`
	Amount    float64 `json:"amount" binding:"required,gt=0"`
	Reason    string  `json:"reason" binding:"required,max=500"`
}
