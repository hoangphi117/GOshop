package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"goshop/services/order/internal/db/sqlc"
	v1dto "goshop/services/order/internal/dto"
	"goshop/services/order/internal/flashsale"
	fskeys "goshop/shared/pkg/flashsale"
)

// ─── Consumer-driven Inbound Ports (Use-Case Interfaces) ──────────────────────

type OrderCheckoutService interface {
	CreateOrder(ctx context.Context, userUUID uuid.UUID, input v1dto.CreateOrderInput) (*v1dto.OrderDTO, error)
}

type OrderQueryService interface {
	GetMyOrders(ctx context.Context, userUUID uuid.UUID, input v1dto.GetOrdersParam) ([]v1dto.OrderSummaryDTO, int32, error)
	GetOrderByUUID(ctx context.Context, userUUID uuid.UUID, orderUUID uuid.UUID) (*v1dto.OrderDTO, error)
	GetAllOrders(ctx context.Context, input v1dto.GetOrdersParam) ([]v1dto.OrderSummaryDTO, int32, error)
	GetOrderInvoicePDF(ctx context.Context, userUUID uuid.UUID, orderUUID uuid.UUID) ([]byte, string, error)
}

type OrderLifecycleService interface {
	UpdateOrderStatus(ctx context.Context, orderUUID uuid.UUID, input v1dto.UpdateOrderStatusInput) (*v1dto.OrderDTO, error)
	CancelOrder(ctx context.Context, userUUID uuid.UUID, orderUUID uuid.UUID, reason *string) (*v1dto.OrderSummaryDTO, error)
	CancelExpiredOrder(ctx context.Context, orderUUID uuid.UUID) error
	UpdateOrderShippingInfo(ctx context.Context, userUUID uuid.UUID, orderUUID uuid.UUID, input v1dto.UpdateOrderShippingInfoInput) (*v1dto.OrderDTO, error)
	UpdateOrderPaymentStatus(ctx context.Context, userUUID uuid.UUID, orderUUID uuid.UUID, input v1dto.UpdateOrderPaymentStatusInput) (*v1dto.OrderDTO, error)
	BulkUpdateStatus(ctx context.Context, input v1dto.BulkUpdateOrderStatusInput) (*v1dto.BulkOperationResultDTO, error)
	BulkCancel(ctx context.Context, userUUID uuid.UUID, input v1dto.BulkCancelOrdersInput) (*v1dto.BulkOperationResultDTO, error)
}

// ─── Consumer-driven Outbound Ports (Narrow Dependency Ports) ─────────────────

// OrderCustomer represents customer information needed within the order domain.
type OrderCustomer struct {
	UserID    int32     `json:"user_id"`
	UserUUID  uuid.UUID `json:"user_uuid"`
	FullName  string    `json:"full_name"`
	Email     string    `json:"email"`
	UserLevel int32     `json:"user_level"`
	Status    int32     `json:"status"`

	// Aliases for seamless migration
	UserUuid     uuid.UUID `json:"-"`
	UserFullname string    `json:"-"`
	UserEmail    string    `json:"-"`
	UserStatus   int32     `json:"-"`
}

func NewOrderCustomer(userID int32, userUUID uuid.UUID, fullName, email string, userLevel, status int32) *OrderCustomer {
	return &OrderCustomer{
		UserID:       userID,
		UserUUID:     userUUID,
		UserUuid:     userUUID,
		FullName:     fullName,
		UserFullname: fullName,
		Email:        email,
		UserEmail:    email,
		UserLevel:    userLevel,
		Status:       status,
		UserStatus:   status,
	}
}

type customerContextKey struct{}

// WithOrderCustomer attaches an authenticated OrderCustomer to the context,
// bypassing redundant repository round-trips when user claims are known.
func WithOrderCustomer(ctx context.Context, customer *OrderCustomer) context.Context {
	return context.WithValue(ctx, customerContextKey{}, customer)
}

// GetOrderCustomerFromContext retrieves an OrderCustomer attached to the context.
func GetOrderCustomerFromContext(ctx context.Context) (*OrderCustomer, bool) {
	if ctx == nil {
		return nil, false
	}
	customer, ok := ctx.Value(customerContextKey{}).(*OrderCustomer)
	return customer, ok && customer != nil
}

// OrderCustomerReader resolves customer information without leaking sqlc.User.
type OrderCustomerReader interface {
	GetByUUID(ctx context.Context, userUUID uuid.UUID) (*OrderCustomer, error)
	GetByID(ctx context.Context, userID int32) (*OrderCustomer, error)
}

// CheckoutProductSnapshot captures product state needed to price and place an order.
type CheckoutProductSnapshot struct {
	ProductID       int32     `json:"product_id"`
	ProductUUID     uuid.UUID `json:"product_uuid"`
	ProductName     string    `json:"product_name"`
	ProductSlug     string    `json:"product_slug"`
	ProductSku      *string   `json:"product_sku,omitempty"`
	ProductImageURL *string   `json:"product_image_url,omitempty"`
	Price           float64   `json:"price"`
	Weight          int       `json:"weight,omitempty"`
	Status          int32     `json:"status"`
}

// CheckoutVariantSnapshot captures variant state (price, sku, title, image) for checkout item resolution.
type CheckoutVariantSnapshot struct {
	VariantID      int32     `json:"variant_id"`
	VariantUUID    uuid.UUID `json:"variant_uuid"`
	ProductID      int32     `json:"product_id"`
	SKU            string    `json:"sku"`
	Title          string    `json:"title"`
	Price          float64   `json:"price"`
	CompareAtPrice *float64  `json:"compare_at_price,omitempty"`
	ImageURL       *string   `json:"image_url,omitempty"`
	Status         string    `json:"status"`
}

// CatalogPort provides product catalog snapshots for checkout.
// Satisfied by CatalogService (or OrderCatalogAdapter in monolith).
type CatalogPort interface {
	GetProductsForCheckout(ctx context.Context, productUUIDs []uuid.UUID) (map[string]CheckoutProductSnapshot, error)
	GetVariantsForCheckout(ctx context.Context, productUUID uuid.UUID) ([]CheckoutVariantSnapshot, error)
}

type DeductItem struct {
	ProductUUID string
	VariantUUID string
	Quantity    int32
}

type RestoreItem struct {
	ProductID   int32
	ProductUUID string
	VariantUUID string
	Quantity    int32
}

// OrderStockPort manages stock reservation and restoration.
// Satisfied by OrderStockGRPCAdapter.
type OrderStockPort interface {
	LockAndDeductStockWithRef(ctx context.Context, items []DeductItem, refID string, refType string, actorID *int32, note *string) error
	RestoreStockWithRef(ctx context.Context, items []RestoreItem, refID string, refType string, actorID *int32, note *string) error
}

// CouponDiscountResult captures the calculation and metadata for an applied coupon.
type CouponDiscountResult struct {
	CouponID         int32   `json:"coupon_id"`
	CouponCode       string  `json:"coupon_code"`
	DiscountAmount   float64 `json:"discount_amount"`
	FinalTotalAmount float64 `json:"final_total_amount"`
}

// OrderCouponPort validates, previews, and registers coupon usage upon checkout.
// Satisfied by CouponService (or OrderCouponAdapter).
type OrderCouponPort interface {
	PreviewCoupon(ctx context.Context, code string, amount float64, userUUID uuid.UUID) (*CouponDiscountResult, error)
	LockAndApplyCoupon(ctx context.Context, couponID int32, userID int32, orderID int32, orderUUID *uuid.UUID) error
	ReleaseCoupon(ctx context.Context, couponID int32, orderID int32, orderUUID *uuid.UUID) error
}

// OrderCartPort clears purchased items from cart.
// Satisfied by CartService.
type OrderCartPort interface {
	RemovePurchasedItems(ctx context.Context, userID int32, productIDs []int32) error
}

// OrderCartUUIDPort provides UUID-first cart clearance for microservices.
type OrderCartUUIDPort interface {
	RemovePurchasedItemsByUUID(ctx context.Context, userUUID uuid.UUID, productUUIDs []uuid.UUID) error
}

// OrderShippingValidatorPort validates or computes carrier shipping fee server-side.
type OrderShippingValidatorPort interface {
	ValidateOrCalculateShippingFee(ctx context.Context, provider string, districtID int, wardCode string, totalWeight int, insuranceValue float64, declaredFee float64) (float64, error)
}

// OrderOutboxPort writes domain events to outbox within a database transaction.
// Satisfied by repository.OutboxRepository.
type OrderOutboxPort interface {
	Insert(ctx context.Context, tx pgx.Tx, aggregateType, aggregateID, eventType string, payload any) (sqlc.OutboxEvent, error)
}

// OrderStorePort is the narrow persistence port for orders.
// Satisfied by repository.OrderRepository.
type OrderStorePort interface {
	Create(ctx context.Context, params sqlc.CreateOrderParams) (sqlc.Order, error)
	GetByUUID(ctx context.Context, orderUUID uuid.UUID) (sqlc.GetOrderByUUIDRow, error)
	GetByID(ctx context.Context, orderID int32) (sqlc.GetOrderByIDRow, error)
	GetAll(ctx context.Context, userID *int32, status *int32, search, orderBy, sort string, limit, offset int32) ([]sqlc.Order, error)
	CountOrders(ctx context.Context, userID *int32, status *int32, search string) (int64, error)
	UpdateStatus(ctx context.Context, tx pgx.Tx, params sqlc.UpdateOrderStatusParams) (sqlc.Order, error)
	CancelOrder(ctx context.Context, tx pgx.Tx, orderUUID uuid.UUID) (sqlc.Order, error)
	UpdateOrderShippingInfo(ctx context.Context, params sqlc.UpdateOrderShippingInfoParams) (sqlc.Order, error)
	UpdateOrderPaymentStatus(ctx context.Context, tx pgx.Tx, params sqlc.UpdateOrderPaymentStatusParams) (sqlc.Order, error)
	UpdateShippingAndStatus(ctx context.Context, tx pgx.Tx, orderUUID uuid.UUID, params sqlc.UpdateOrderShippingAndStatusParams) (sqlc.Order, error)
	GetByShippingCode(ctx context.Context, shippingCode string) (sqlc.GetOrderByShippingCodeRow, error)
	MarkDeliveredByShippingCode(ctx context.Context, tx pgx.Tx, shippingCode string) (sqlc.Order, error)
	MarkDeliveredByUUID(ctx context.Context, tx pgx.Tx, orderUUID uuid.UUID) (sqlc.Order, error)
	CancelShipping(ctx context.Context, tx pgx.Tx, orderUUID uuid.UUID) (sqlc.Order, error)
	GetActiveShippedOrders(ctx context.Context, limit int32) ([]sqlc.Order, error)
}

// OrderItemStorePort is the narrow persistence port for order line items.
// Satisfied by repository.OrderItemRepository.
type OrderItemStorePort interface {
	Create(ctx context.Context, tx pgx.Tx, params sqlc.CreateOrderItemParams) (sqlc.OrderItem, error)
	GetByOrderID(ctx context.Context, orderID int32) ([]sqlc.GetOrderItemsByOrderIDRow, error)
}

// OrderTrackingPort records timeline lifecycle events.
// Satisfied by repository.TrackingRepository.
type OrderTrackingPort interface {
	InsertEvent(ctx context.Context, tx pgx.Tx, params sqlc.InsertTrackingEventParams) (sqlc.OrderTrackingEvent, error)
	GetByOrderID(ctx context.Context, orderID int32) ([]sqlc.OrderTrackingEvent, error)
}

// OrderReturnStorePort is the narrow persistence port for returns.
// Satisfied by repository.OrderReturnsRepository.
type OrderReturnStorePort interface {
	Create(ctx context.Context, tx pgx.Tx, params sqlc.CreateOrderReturnParams) (sqlc.OrderReturn, error)
	GetActiveByOrderID(ctx context.Context, orderID int32) (sqlc.OrderReturn, error)
	GetLatestByOrderID(ctx context.Context, orderID int32) (sqlc.OrderReturn, error)
	GetReturns(ctx context.Context, params sqlc.AdminGetReturnsParams) ([]sqlc.AdminGetReturnsRow, error)
	GetByUUID(ctx context.Context, returnUUID uuid.UUID) (sqlc.OrderReturn, error)
	CountReturns(ctx context.Context, params sqlc.AdminCountReturnsParams) (int64, error)
	GetReturnsByUserID(ctx context.Context, params sqlc.GetReturnsByUserIDParams) ([]sqlc.GetReturnsByUserIDRow, error)
	CountReturnsByUserID(ctx context.Context, params sqlc.CountReturnsByUserIDParams) (int64, error)
	AdminGetReturnByUUID(ctx context.Context, returnUUID uuid.UUID) (sqlc.AdminGetReturnByUUIDRow, error)
	AdminGetLatestReturnByOrderID(ctx context.Context, orderID int32) (sqlc.AdminGetLatestReturnByOrderIDRow, error)
	UpdateStatus(ctx context.Context, tx pgx.Tx, params sqlc.UpdateReturnStatusParams) (sqlc.OrderReturn, error)
	UpdateReturnShippingInfo(ctx context.Context, tx pgx.Tx, params sqlc.UpdateReturnShippingInfoParams) (sqlc.OrderReturn, error)
	UpdateReturnBankAccount(ctx context.Context, tx pgx.Tx, params sqlc.UpdateReturnBankAccountParams) (sqlc.OrderReturn, error)
}

// ShippingWebhookPort is the narrow persistence port for shipping webhook events.
// Satisfied by repository.WebhookEventRepository.
type ShippingWebhookPort interface {
	InsertEvent(ctx context.Context, tx pgx.Tx, params sqlc.InsertWebhookEventParams) (sqlc.WebhookEvent, error)
	MarkProcessed(ctx context.Context, tx pgx.Tx, eventID int32) error
}

// OrderPaymentRefundPort handles issuing refunds via payment service.
// Satisfied by PaymentService.
type OrderPaymentRefundPort interface {
	RefundPayment(ctx context.Context, idempotencyKey string, input v1dto.RefundPaymentInput) (v1dto.PaymentTransactionDTO, error)
}

// OrderFlashSalePort abstracts the Redis Lua flash-sale engine used by the
// Checkout Saga (lookup, atomic reserve, compensation release) and OrderLifecycleService
// (post-order cancellation / payment-expiry release).
type OrderFlashSalePort interface {
	LookupItem(ctx context.Context, productUUID, variantUUID string) (fskeys.ItemMeta, bool, error)
	ReserveOrderItems(ctx context.Context, orderUUID, userUUID string, items []flashsale.ReserveItemRequest) ([]flashsale.ReserveResult, error)
	ReleaseOrder(ctx context.Context, orderUUID string) (flashsale.ReleaseResult, error)
}

var _ OrderFlashSalePort = (*flashsale.Engine)(nil)
