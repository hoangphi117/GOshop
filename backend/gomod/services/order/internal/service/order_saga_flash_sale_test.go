package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"goshop/contracts/events"
	"goshop/services/order/internal/db/sqlc"
	v1dto "goshop/services/order/internal/dto"
	orderflashsale "goshop/services/order/internal/flashsale"
	orderservice "goshop/services/order/internal/service"
	fskeys "goshop/shared/pkg/flashsale"
	"goshop/shared/pkg/utils"
	"goshop/shared/testutils"
)

type mockOrderFlashSalePort struct {
	lookupFn  func(ctx context.Context, productUUID, variantUUID string) (fskeys.ItemMeta, bool, error)
	reserveFn func(ctx context.Context, orderUUID, userUUID string, items []orderflashsale.ReserveItemRequest) ([]orderflashsale.ReserveResult, error)
	releaseFn func(ctx context.Context, orderUUID string) (orderflashsale.ReleaseResult, error)
}

func (m *mockOrderFlashSalePort) LookupItem(ctx context.Context, productUUID, variantUUID string) (fskeys.ItemMeta, bool, error) {
	if m.lookupFn != nil {
		return m.lookupFn(ctx, productUUID, variantUUID)
	}
	return fskeys.ItemMeta{}, false, nil
}

func (m *mockOrderFlashSalePort) ReserveOrderItems(ctx context.Context, orderUUID, userUUID string, items []orderflashsale.ReserveItemRequest) ([]orderflashsale.ReserveResult, error) {
	if m.reserveFn != nil {
		return m.reserveFn(ctx, orderUUID, userUUID, items)
	}
	return nil, nil
}

func (m *mockOrderFlashSalePort) ReleaseOrder(ctx context.Context, orderUUID string) (orderflashsale.ReleaseResult, error) {
	if m.releaseFn != nil {
		return m.releaseFn(ctx, orderUUID)
	}
	return orderflashsale.ReleaseResult{Status: "NOOP"}, nil
}

func TestOrderSagaOrchestrator_FlashSaleReservePersistAndCompensate(t *testing.T) {
	now := time.Now().UTC().Unix()

	t.Run("Reserves flash sale before stock, persists flash_sale_uuid, emits in outbox", func(t *testing.T) {
		ctx := context.Background()
		mockSagaRepo, mockStockPort, mockCouponPort, mockOrderStore, mockOrderItemStore, mockTrackingStore, mockOutboxStore, mockCartPort, customer, prod1UUID, _ := setupSagaTestDependencies()
		ctx = orderservice.WithOrderCustomer(ctx, customer)

		saleUUID := uuid.New()
		var callOrder []string
		var capturedItemParams sqlc.CreateOrderItemParams
		var capturedOutbox events.OrderCreatedEvent

		mockSagaRepo.GetByIdempotencyKeyFunc = func(context.Context, uuid.UUID, string) (sqlc.OrderSaga, error) {
			return sqlc.OrderSaga{}, pgx.ErrNoRows
		}
		mockSagaRepo.StartFunc = func(_ context.Context, _ pgx.Tx, params sqlc.StartSagaParams) (sqlc.OrderSaga, error) {
			return sqlc.OrderSaga{OrderUuid: params.OrderUuid, State: orderservice.SagaStateStarted}, nil
		}
		mockSagaRepo.ConfirmFunc = func(context.Context, pgx.Tx, uuid.UUID) (bool, error) {
			return true, nil
		}

		mockCatalog := &MockCatalogPort{
			GetProductsForCheckoutFunc: func(context.Context, []uuid.UUID) (map[string]orderservice.CheckoutProductSnapshot, error) {
				return map[string]orderservice.CheckoutProductSnapshot{
					prod1UUID: {ProductID: 1, ProductUUID: uuid.MustParse(prod1UUID), ProductName: "Flash Keyboard", ProductSlug: "flash-kb", Price: 1000000, Status: orderservice.ProductStatusActive},
				}, nil
			},
		}

		mockFS := &mockOrderFlashSalePort{
			lookupFn: func(_ context.Context, pUUID, _ string) (fskeys.ItemMeta, bool, error) {
				return fskeys.ItemMeta{
					SaleUUID:  saleUUID.String(),
					ItemKey:   pUUID,
					Price:     500000,
					Limit:     2,
					StartUnix: now - 60,
					EndUnix:   now + 600,
				}, true, nil
			},
			reserveFn: func(_ context.Context, _, _ string, items []orderflashsale.ReserveItemRequest) ([]orderflashsale.ReserveResult, error) {
				callOrder = append(callOrder, "RESERVE_FLASH_SALE")
				require.Len(t, items, 1)
				return []orderflashsale.ReserveResult{{SaleUUID: saleUUID.String(), ItemKey: prod1UUID, Quantity: 1, Price: 500000}}, nil
			},
		}

		mockStockPort.LockAndDeductStockWithRefFunc = func(context.Context, []orderservice.DeductItem, string, string, *int32, *string) error {
			callOrder = append(callOrder, "RESERVE_STOCK")
			return nil
		}

		mockOrderStore.CreateFunc = func(_ context.Context, params sqlc.CreateOrderParams) (sqlc.Order, error) {
			return sqlc.Order{
				OrderID:          55,
				OrderUuid:        params.OrderUuid,
				OrderNumber:      params.OrderNumber,
				OrderTotalAmount: params.OrderTotalAmount,
			}, nil
		}
		mockOrderItemStore.CreateFunc = func(_ context.Context, _ pgx.Tx, params sqlc.CreateOrderItemParams) (sqlc.OrderItem, error) {
			capturedItemParams = params
			return sqlc.OrderItem{OrderItemID: 1, OrderItemUuid: uuid.New(), OrderItemOrderID: params.OrderItemOrderID}, nil
		}
		mockOutboxStore.InsertFunc = func(_ context.Context, _ pgx.Tx, _, _, _ string, payload any) (sqlc.OutboxEvent, error) {
			if ev, ok := payload.(events.OrderCreatedEvent); ok {
				capturedOutbox = ev
			}
			return sqlc.OutboxEvent{EventID: 1}, nil
		}

		pricingSvc := orderservice.NewOrderPricingService(mockCouponPort)
		orch := orderservice.NewOrderSagaOrchestrator(
			mockSagaRepo, testutils.NewNoopTxManager(), pricingSvc, mockCatalog, mockStockPort,
			mockOrderStore, mockOrderItemStore, &MockCustomerReader{}, mockCartPort, mockCouponPort,
			mockTrackingStore, nil, mockOutboxStore,
		).WithFlashSalePort(mockFS)

		res, err := orch.ExecuteCheckoutSaga(ctx, customer.UserUUID, "idem-fs-ok", v1dto.CreateOrderInput{
			ShippingName:    "Buyer",
			ShippingPhone:   "0901234567",
			ShippingAddress: "123 St",
			ShippingFee:     30000,
			PaymentMethod:   1,
			Items:           []v1dto.CreateOrderItemInput{{ProductUUID: prod1UUID, Quantity: 1}},
		})
		require.NoError(t, err)
		require.NotNil(t, res)
		assert.Equal(t, []string{"RESERVE_FLASH_SALE", "RESERVE_STOCK"}, callOrder)
		assert.Equal(t, float64(530000), res.TotalAmount, "flash sale price 500k + shipping 30k")
		require.NotNil(t, capturedItemParams.OrderItemFlashSaleUuid)
		assert.Equal(t, saleUUID, *capturedItemParams.OrderItemFlashSaleUuid)
		require.Len(t, capturedOutbox.Items, 1)
		require.NotNil(t, capturedOutbox.Items[0].FlashSaleUUID)
		assert.Equal(t, saleUUID.String(), *capturedOutbox.Items[0].FlashSaleUUID)
	})

	t.Run("Stock deduction failure after RESERVE_FLASH_SALE releases flash reservation", func(t *testing.T) {
		ctx := context.Background()
		mockSagaRepo, mockStockPort, mockCouponPort, mockOrderStore, mockOrderItemStore, mockTrackingStore, mockOutboxStore, mockCartPort, customer, prod1UUID, _ := setupSagaTestDependencies()
		ctx = orderservice.WithOrderCustomer(ctx, customer)

		saleUUID := uuid.New()
		var currentSaga sqlc.OrderSaga
		mockSagaRepo.GetByIdempotencyKeyFunc = func(context.Context, uuid.UUID, string) (sqlc.OrderSaga, error) {
			return sqlc.OrderSaga{}, pgx.ErrNoRows
		}
		mockSagaRepo.StartFunc = func(_ context.Context, _ pgx.Tx, params sqlc.StartSagaParams) (sqlc.OrderSaga, error) {
			currentSaga = sqlc.OrderSaga{OrderUuid: params.OrderUuid, State: orderservice.SagaStateStarted, Snapshot: params.Snapshot}
			return currentSaga, nil
		}
		mockSagaRepo.UpdateStepFunc = func(_ context.Context, _ pgx.Tx, _ uuid.UUID, step *string, snap []byte) (bool, error) {
			currentSaga.LastStep = step
			currentSaga.Snapshot = snap
			return true, nil
		}
		mockSagaRepo.GetByOrderUUIDFunc = func(context.Context, uuid.UUID) (sqlc.OrderSaga, error) {
			return currentSaga, nil
		}
		mockSagaRepo.ClaimForCompensationFunc = func(context.Context, pgx.Tx, uuid.UUID, *string) (bool, error) {
			currentSaga.State = orderservice.SagaStateCompensating
			return true, nil
		}
		mockSagaRepo.MarkFailedFunc = func(context.Context, pgx.Tx, uuid.UUID, *string) (bool, error) {
			currentSaga.State = orderservice.SagaStateFailed
			return true, nil
		}

		mockCatalog := &MockCatalogPort{
			GetProductsForCheckoutFunc: func(context.Context, []uuid.UUID) (map[string]orderservice.CheckoutProductSnapshot, error) {
				return map[string]orderservice.CheckoutProductSnapshot{
					prod1UUID: {ProductID: 1, ProductUUID: uuid.MustParse(prod1UUID), ProductName: "Flash Mouse", Price: 1000000, Status: orderservice.ProductStatusActive},
				}, nil
			},
		}

		var compOrder []string
		mockFS := &mockOrderFlashSalePort{
			lookupFn: func(_ context.Context, pUUID, _ string) (fskeys.ItemMeta, bool, error) {
				return fskeys.ItemMeta{SaleUUID: saleUUID.String(), ItemKey: pUUID, Price: 400000, Limit: 2, StartUnix: now - 60, EndUnix: now + 600}, true, nil
			},
			reserveFn: func(_ context.Context, _, _ string, _ []orderflashsale.ReserveItemRequest) ([]orderflashsale.ReserveResult, error) {
				return []orderflashsale.ReserveResult{{SaleUUID: saleUUID.String(), ItemKey: prod1UUID, Quantity: 1, Price: 400000}}, nil
			},
			releaseFn: func(_ context.Context, _ string) (orderflashsale.ReleaseResult, error) {
				compOrder = append(compOrder, "RELEASE_FLASH_SALE")
				return orderflashsale.ReleaseResult{Status: "RELEASED", ReleasedCount: 1}, nil
			},
		}
		mockStockPort.LockAndDeductStockWithRefFunc = func(context.Context, []orderservice.DeductItem, string, string, *int32, *string) error {
			return errors.New("inventory gRPC unavailable")
		}
		mockStockPort.RestoreStockWithRefFunc = func(context.Context, []orderservice.RestoreItem, string, string, *int32, *string) error {
			compOrder = append(compOrder, "RESTORE_STOCK")
			return nil
		}

		orch := orderservice.NewOrderSagaOrchestrator(
			mockSagaRepo, testutils.NewNoopTxManager(), orderservice.NewOrderPricingService(mockCouponPort),
			mockCatalog, mockStockPort, mockOrderStore, mockOrderItemStore, &MockCustomerReader{},
			mockCartPort, mockCouponPort, mockTrackingStore, nil, mockOutboxStore,
		).WithFlashSalePort(mockFS)

		_, err := orch.ExecuteCheckoutSaga(ctx, customer.UserUUID, "idem-fs-comp", v1dto.CreateOrderInput{
			Items: []v1dto.CreateOrderItemInput{{ProductUUID: prod1UUID, Quantity: 1}},
		})
		require.Error(t, err)
		assert.Equal(t, []string{"RELEASE_FLASH_SALE", "RESTORE_STOCK"}, compOrder)
		assert.Equal(t, orderservice.SagaStateFailed, currentSaga.State)
	})

	t.Run("Coupon policy excludes flash items from coupon base", func(t *testing.T) {
		ctx := context.Background()
		var previewedAmount float64
		couponID := int32(9)
		mockCoupon := &MockOrderCouponPort{
			PreviewCouponFunc: func(_ context.Context, code string, amount float64, _ uuid.UUID) (*orderservice.CouponDiscountResult, error) {
				previewedAmount = amount
				return &orderservice.CouponDiscountResult{
					CouponID:       couponID,
					CouponCode:     code,
					DiscountAmount: 20000,
				}, nil
			},
		}
		pricingSvc := orderservice.NewOrderPricingService(mockCoupon)
		code := "SAVE20K"

		// Flash-only cart -> 400 BadRequest
		_, err := pricingSvc.CalculateOrderTotals(ctx, []orderservice.ItemPriceInput{
			{ProductID: 1, ProductName: "Flash", Price: 100000, Quantity: 1, IsFlashSale: true},
		}, &code, 1, 0, time.Now())
		require.Error(t, err)
		var appErr *utils.AppError
		require.ErrorAs(t, err, &appErr)
		assert.Equal(t, utils.ErrCodeBadRequest, appErr.Code)

		// Mixed cart -> coupon applies ONLY to non-flash subtotal (200k), not 300k
		res, err := pricingSvc.CalculateOrderTotals(ctx, []orderservice.ItemPriceInput{
			{ProductID: 1, ProductName: "Flash", Price: 100000, Quantity: 1, IsFlashSale: true},
			{ProductID: 2, ProductName: "Normal", Price: 200000, Quantity: 1, IsFlashSale: false},
		}, &code, 1, 10000, time.Now())
		require.NoError(t, err)
		assert.Equal(t, float64(200000), previewedAmount)
		assert.Equal(t, float64(290000), res.FinalTotalAmount)
	})

	t.Run("CancelOrder releases flash sale reservation and emits flash_sale_uuid in outbox", func(t *testing.T) {
		ctx := context.Background()
		ownerUUID := uuid.New()
		orderUUID := uuid.New()
		saleUUID := uuid.New()
		prodUUID := uuid.New()

		releasedOrderUUID := ""
		mockFS := &mockOrderFlashSalePort{
			releaseFn: func(_ context.Context, oUUID string) (orderflashsale.ReleaseResult, error) {
				releasedOrderUUID = oUUID
				return orderflashsale.ReleaseResult{Status: "RELEASED", ReleasedCount: 1}, nil
			},
		}

		mockOrderRepo := &MockOrderRepository{
			GetByUUIDFunc: func(context.Context, uuid.UUID) (sqlc.GetOrderByUUIDRow, error) {
				return sqlc.GetOrderByUUIDRow{
					OrderID: 77, OrderUuid: orderUUID, OrderNumber: "ORD-FS-77",
					OrderUserID: 10, OrderStatus: orderservice.OrderStatusPending, UserUuid: ownerUUID,
				}, nil
			},
			CancelOrderFunc: func(context.Context, pgx.Tx, uuid.UUID) (sqlc.Order, error) {
				return sqlc.Order{OrderID: 77, OrderUuid: orderUUID, OrderStatus: orderservice.OrderStatusCancelled}, nil
			},
		}
		mockItemRepo := &MockOrderItemRepository{
			GetByOrderIDFunc: func(context.Context, int32) ([]sqlc.GetOrderItemsByOrderIDRow, error) {
				return []sqlc.GetOrderItemsByOrderIDRow{
					{
						OrderItemProductID:     1,
						OrderItemProductUuid:   prodUUID,
						OrderItemQuantity:      1,
						OrderItemFlashSaleUuid: &saleUUID,
					},
				}, nil
			},
		}
		var capturedCancel events.OrderCancelledEvent
		mockOutbox := &MockOutboxRepository{
			InsertFunc: func(_ context.Context, _ pgx.Tx, _, _, _ string, payload any) (sqlc.OutboxEvent, error) {
				if ev, ok := payload.(events.OrderCancelledEvent); ok {
					capturedCancel = ev
				}
				return sqlc.OutboxEvent{EventID: 1}, nil
			},
		}
		custReader := &MockCustomerReader{
			GetByUUIDFunc: func(context.Context, uuid.UUID) (*orderservice.OrderCustomer, error) {
				return orderservice.NewOrderCustomer(10, ownerUUID, "Owner", "o@example.com", orderservice.RoleMember, 1), nil
			},
		}

		svc := orderservice.NewOrderService(
			testutils.NewNoopTxManager(),
			orderservice.NewOrderPricingService(&MockOrderCouponPort{}),
			&MockCatalogPort{},
			&MockOrderStockPort{},
			mockOrderRepo,
			mockItemRepo,
			custReader,
			&MockCartService{},
			&MockOrderCouponPort{},
			&MockTrackingRepository{},
			nil,
			mockOutbox,
		)
		svc.SetFlashSalePort(mockFS)

		_, err := svc.CancelOrder(ctx, ownerUUID, orderUUID, nil)
		require.NoError(t, err)
		assert.Equal(t, orderUUID.String(), releasedOrderUUID)
		require.Len(t, capturedCancel.Items, 1)
		require.NotNil(t, capturedCancel.Items[0].FlashSaleUUID)
		assert.Equal(t, saleUUID.String(), *capturedCancel.Items[0].FlashSaleUUID)
	})
}
