package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"goshop/contracts/events"
	"goshop/services/order/internal/db/sqlc"
	v1dto "goshop/services/order/internal/dto"
	"goshop/services/order/internal/flashsale"
	"goshop/services/order/internal/repository"
	"goshop/shared/pkg/cache"
	"goshop/shared/pkg/db"
	fskeys "goshop/shared/pkg/flashsale"
	"goshop/shared/pkg/logger"
	"goshop/shared/pkg/utils"
)

// Saga Step Constants
const (
	SagaStepValidate         = "VALIDATE"
	SagaStepReserveFlashSale = "RESERVE_FLASH_SALE"
	SagaStepReserveStock     = "RESERVE_STOCK"
	SagaStepApplyCoupon      = "APPLY_COUPON"
	SagaStepPersistOrder     = "PERSIST_ORDER"
	SagaStepClearCart        = "CLEAR_CART"
	SagaStepEmitOutbox       = "EMIT_OUTBOX"
	SagaStepComplete         = "COMPLETE"
)

// Saga State Constants
const (
	SagaStateStarted      = "STARTED"
	SagaStateCompensating = "COMPENSATING"
	SagaStateConfirmed    = "CONFIRMED"
	SagaStateFailed       = "FAILED"
	SagaStateStuck        = "STUCK"

	maxSagaCompensationAttempts int32 = 10
)

// SagaDeductItem stores product mapping for stock deduction and compensation.
type SagaDeductItem struct {
	ProductUUID string `json:"product_uuid"`
	VariantUUID string `json:"variant_uuid,omitempty"`
	ProductID   int32  `json:"product_id"`
	Quantity    int32  `json:"quantity"`
}

// SagaFlashReservation records a flash-sale slot reservation intent for compensation.
type SagaFlashReservation struct {
	SaleUUID string  `json:"sale_uuid"`
	ItemKey  string  `json:"item_key"`
	Quantity int32   `json:"quantity"`
	Price    float64 `json:"price"`
}

// SagaSnapshot holds checkpoint data for forward progress and backwards compensation.
type SagaSnapshot struct {
	OrderUUID           uuid.UUID              `json:"order_uuid"`
	OrderNumber         string                 `json:"order_number"`
	PersistedOrderUUID  *uuid.UUID             `json:"persisted_order_uuid,omitempty"`
	UserUUID            uuid.UUID              `json:"user_uuid"`
	UserID              int32                  `json:"user_id"`
	FlashSaleReserved   bool                   `json:"flash_sale_reserved"`
	FlashReservations   []SagaFlashReservation `json:"flash_reservations,omitempty"`
	StockReserved       bool                   `json:"stock_reserved"`
	DeductItems         []SagaDeductItem       `json:"deduct_items,omitempty"`
	CouponApplied       bool                   `json:"coupon_applied"`
	AppliedCouponID     *int32                 `json:"applied_coupon_id,omitempty"`
	AppliedCouponCode   *string                `json:"applied_coupon_code,omitempty"`
	OrderPersisted      bool                   `json:"order_persisted"`
	OrderID             int32                  `json:"order_id,omitempty"`
	PurchasedProductIDs []int32                `json:"purchased_product_ids,omitempty"`
	CartCleared         bool                   `json:"cart_cleared"`
	OutboxEmitted       bool                   `json:"outbox_emitted"`
	FailureStep         string                 `json:"failure_step,omitempty"`
	FailureReason       string                 `json:"failure_reason,omitempty"`
}

type OrderSagaOrchestrator interface {
	OrderCheckoutService
	ExecuteCheckoutSaga(ctx context.Context, userUUID uuid.UUID, idempotencyKey string, input v1dto.CreateOrderInput) (*v1dto.OrderDTO, error)
	CompensateSaga(ctx context.Context, orderUUID uuid.UUID, failureReason string) error
	GetSagaStatus(ctx context.Context, orderUUID uuid.UUID) (*sqlc.OrderSaga, error)
	WithShippingValidator(v OrderShippingValidatorPort) OrderSagaOrchestrator
	WithFlashSalePort(p OrderFlashSalePort) OrderSagaOrchestrator
}

type orderSagaOrchestrator struct {
	sagaRepo          repository.SagaRepository
	txManager         db.TxManager
	pricingService    OrderPricingService
	catalogPort       CatalogPort
	stockPort         OrderStockPort
	orderStore        OrderStorePort
	orderItemStore    OrderItemStorePort
	userReader        OrderCustomerReader
	cartPort          OrderCartPort
	couponPort        OrderCouponPort
	trackingStore     OrderTrackingPort
	cache             cache.RedisCacheService
	outboxStore       OrderOutboxPort
	shippingValidator OrderShippingValidatorPort
	flashSalePort     OrderFlashSalePort
}

func (s *orderSagaOrchestrator) WithShippingValidator(v OrderShippingValidatorPort) OrderSagaOrchestrator {
	s.shippingValidator = v
	return s
}

func (s *orderSagaOrchestrator) WithFlashSalePort(p OrderFlashSalePort) OrderSagaOrchestrator {
	s.flashSalePort = p
	return s
}

func NewOrderSagaOrchestrator(
	sagaRepo repository.SagaRepository,
	txManager db.TxManager,
	pricingService OrderPricingService,
	catalogPort CatalogPort,
	stockPort OrderStockPort,
	orderStore OrderStorePort,
	orderItemStore OrderItemStorePort,
	userReader OrderCustomerReader,
	cartPort OrderCartPort,
	couponPort OrderCouponPort,
	trackingStore OrderTrackingPort,
	cacheService cache.RedisCacheService,
	outboxStore ...OrderOutboxPort,
) OrderSagaOrchestrator {
	var outboxPort OrderOutboxPort
	if len(outboxStore) > 0 {
		outboxPort = outboxStore[0]
	}
	return &orderSagaOrchestrator{
		sagaRepo:       sagaRepo,
		txManager:      txManager,
		pricingService: pricingService,
		catalogPort:    catalogPort,
		stockPort:      stockPort,
		orderStore:     orderStore,
		orderItemStore: orderItemStore,
		userReader:     userReader,
		cartPort:       cartPort,
		couponPort:     couponPort,
		trackingStore:  trackingStore,
		cache:          cacheService,
		outboxStore:    outboxPort,
	}
}

var _ OrderCheckoutService = (*orderSagaOrchestrator)(nil)

func (s *orderSagaOrchestrator) GetSagaStatus(ctx context.Context, orderUUID uuid.UUID) (*sqlc.OrderSaga, error) {
	saga, err := s.sagaRepo.GetByOrderUUID(ctx, orderUUID)
	if err != nil {
		return nil, err
	}
	return &saga, nil
}

// CreateOrder satisfies the OrderCheckoutService port.
func (s *orderSagaOrchestrator) CreateOrder(ctx context.Context, userUUID uuid.UUID, input v1dto.CreateOrderInput) (*v1dto.OrderDTO, error) {
	return s.ExecuteCheckoutSaga(ctx, userUUID, input.IdempotencyKey, input)
}

func (s *orderSagaOrchestrator) ExecuteCheckoutSaga(
	ctx context.Context,
	userUUID uuid.UUID,
	idempotencyKey string,
	input v1dto.CreateOrderInput,
) (*v1dto.OrderDTO, error) {
	if strings.TrimSpace(idempotencyKey) == "" {
		idempotencyKey = uuid.New().String()
	}

	// 0. Idempotency Gate
	existing, err := s.sagaRepo.GetByIdempotencyKey(ctx, userUUID, idempotencyKey)
	if err == nil {
		switch existing.State {
		case SagaStateConfirmed:
			return s.fetchExistingOrderDTO(ctx, existing)
		case SagaStateStarted:
			return nil, utils.NewError(utils.ErrCodeConflict, "A checkout request with this idempotency key is already in progress")
		case SagaStateCompensating, SagaStateFailed, SagaStateStuck:
			reason := "checkout failed"
			if existing.FailureReason != nil && *existing.FailureReason != "" {
				reason = *existing.FailureReason
			}
			return nil, utils.NewError(utils.ErrCodeConflict, fmt.Sprintf("Checkout previously failed with: %s", reason))
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to check saga idempotency", err)
	}

	// Resolve Customer: trust verified JWT claims when UserID and Email are populated
	// so burst traffic does not overload the identity service.
	var user *OrderCustomer
	if cust, ok := GetOrderCustomerFromContext(ctx); ok && cust.UserUUID == userUUID && cust.UserID > 0 && cust.UserEmail != "" {
		resolved := *cust
		if resolved.UserFullname == "" {
			fullName := strings.TrimSpace(input.ShippingName)
			if fullName == "" {
				fullName = resolved.UserEmail
			}
			resolved.FullName = fullName
			resolved.UserFullname = fullName
		}
		user = &resolved
	} else {
		var err error
		user, err = s.userReader.GetByUUID(ctx, userUUID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, utils.NewError(utils.ErrCodeNotFound, "User not found")
			}
			return nil, utils.WrapError(utils.ErrCodeInternal, "Failed to get user", err)
		}
	}

	// Pre-validate item UUIDs, duplicate keys, and look up active flash sale metadata
	// in Redis before persisting a saga or calling catalog/carrier services, so sold-out
	// flash-sale losers fail fast at the Redis Lua gate.
	productMapInput := make(map[string]int32, len(input.Items))
	uniqueProductUUIDMap := make(map[uuid.UUID]struct{}, len(input.Items))
	parsedVariantUUIDs := make(map[int]uuid.UUID, len(input.Items))
	flashLineMeta := make(map[int]fskeys.ItemMeta)
	flashRequests := make([]flashsale.ReserveItemRequest, 0)
	nowUnix := time.Now().UTC().Unix()

	orderUUID := uuid.New()
	orderNumber := GenerateOrderNumber(user.UserID)

	for i, item := range input.Items {
		itemKey := item.ProductUUID
		var variantStr string
		if item.VariantUUID != nil && strings.TrimSpace(*item.VariantUUID) != "" {
			variantStr = strings.TrimSpace(*item.VariantUUID)
			itemKey = item.ProductUUID + ":" + variantStr
			vUUID, vParseErr := uuid.Parse(variantStr)
			if vParseErr != nil {
				return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid variant UUID: "+*item.VariantUUID)
			}
			parsedVariantUUIDs[i] = vUUID
		}
		if _, exists := productMapInput[itemKey]; exists {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Duplicate product in order")
		}
		productMapInput[itemKey] = item.Quantity

		parsed, parseErr := uuid.Parse(item.ProductUUID)
		if parseErr != nil {
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Invalid product UUID: "+item.ProductUUID)
		}
		uniqueProductUUIDMap[parsed] = struct{}{}

		if s.flashSalePort != nil {
			meta, found, fsErr := s.flashSalePort.LookupItem(ctx, item.ProductUUID, variantStr)
			if fsErr != nil {
				return nil, fsErr
			}
			// Only apply flash sale pricing & reservation when within the active campaign window;
			// pre-warmed scheduled campaigns before starts_at sell at regular price.
			if found && nowUnix >= meta.StartUnix && nowUnix < meta.EndUnix {
				flashLineMeta[i] = meta
				flashRequests = append(flashRequests, flashsale.ReserveItemRequest{
					OrderUUID:        orderUUID.String(),
					UserUUID:         user.UserUuid.String(),
					SaleUUID:         meta.SaleUUID,
					ItemKey:          meta.ItemKey,
					Quantity:         item.Quantity,
					ExpectedSaleUUID: meta.SaleUUID,
				})
			}
		}
	}

	payloadBytes, err := json.Marshal(input)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeBadRequest, "invalid order payload", err)
	}

	stepInitial := SagaStepValidate
	snapshot := SagaSnapshot{
		OrderUUID:   orderUUID,
		OrderNumber: orderNumber,
		UserUUID:    userUUID,
		UserID:      user.UserID,
	}
	if len(flashRequests) > 0 {
		stepInitial = SagaStepReserveFlashSale
		snapshot.FlashReservations = make([]SagaFlashReservation, len(flashRequests))
		for i, fr := range flashRequests {
			snapshot.FlashReservations[i] = SagaFlashReservation{
				SaleUUID: fr.SaleUUID,
				ItemKey:  fr.ItemKey,
				Quantity: fr.Quantity,
			}
		}
	}
	snapBytes, _ := json.Marshal(snapshot)

	// Persist Initial Saga Record (CAS Start)
	_, err = s.sagaRepo.Start(ctx, nil, sqlc.StartSagaParams{
		OrderUuid:      orderUUID,
		UserUuid:       userUUID,
		IdempotencyKey: idempotencyKey,
		LastStep:       &stepInitial,
		Payload:        payloadBytes,
		Snapshot:       snapBytes,
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// Race condition: another concurrent call inserted the same idempotency key
			existingRace, raceErr := s.sagaRepo.GetByIdempotencyKey(ctx, userUUID, idempotencyKey)
			if raceErr == nil && existingRace.State == SagaStateConfirmed {
				return s.fetchExistingOrderDTO(ctx, existingRace)
			}
			return nil, utils.NewError(utils.ErrCodeConflict, "Concurrent checkout with this idempotency key in progress")
		}
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to initialize order saga", err)
	}

	checkpoint := func(stepCtx context.Context, step string) error {
		sBytes, err := json.Marshal(snapshot)
		if err != nil {
			return err
		}
		_, err = s.sagaRepo.UpdateStep(stepCtx, nil, orderUUID, &step, sBytes)
		if err != nil {
			logger.Log.Warn().Err(err).Str("step", step).Str("order_uuid", orderUUID.String()).Msg("Failed to update saga step checkpoint")
		}
		return err
	}

	/* ====================== STEP 1: RESERVE_FLASH_SALE (fail-fast in Redis) ====================== */
	if len(flashRequests) > 0 && s.flashSalePort != nil {
		reserved, fsErr := s.flashSalePort.ReserveOrderItems(ctx, orderUUID.String(), user.UserUuid.String(), flashRequests)
		if fsErr != nil {
			s.compensateAndFail(ctx, orderUUID, fmt.Sprintf("Flash sale reservation failed: %v", fsErr), SagaStepReserveFlashSale)
			return nil, fsErr
		}
		snapshot.FlashSaleReserved = true
		snapshot.FlashReservations = make([]SagaFlashReservation, len(reserved))
		for i, r := range reserved {
			snapshot.FlashReservations[i] = SagaFlashReservation{
				SaleUUID: r.SaleUUID,
				ItemKey:  r.ItemKey,
				Quantity: r.Quantity,
				Price:    r.Price,
			}
		}
	}

	// Detach from client request cancellation once an external reservation succeeds
	// so post-reservation validation, stock reservation, and compensation cannot be aborted.
	postReserveCtx := ctx
	var postReserveCancel context.CancelFunc
	if snapshot.FlashSaleReserved {
		var cancel context.CancelFunc
		postReserveCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		postReserveCancel = cancel
		defer postReserveCancel()
	}

	/* ====================== STEP 2: VALIDATE ====================== */
	productUUIDs := make([]uuid.UUID, 0, len(uniqueProductUUIDMap))
	for pu := range uniqueProductUUIDMap {
		productUUIDs = append(productUUIDs, pu)
	}

	productSnapshots, err := s.catalogPort.GetProductsForCheckout(postReserveCtx, productUUIDs)
	if err != nil {
		s.compensateAndFail(postReserveCtx, orderUUID, "Product catalog lookup failed", SagaStepValidate)
		return nil, err
	}
	if len(productSnapshots) < len(productUUIDs) {
		s.compensateAndFail(postReserveCtx, orderUUID, "One or more products not found", SagaStepValidate)
		return nil, utils.NewError(utils.ErrCodeNotFound, "One or more products not found")
	}

	for _, item := range input.Items {
		p, ok := productSnapshots[item.ProductUUID]
		if !ok {
			s.compensateAndFail(postReserveCtx, orderUUID, "Product not found: "+item.ProductUUID, SagaStepValidate)
			return nil, utils.NewError(utils.ErrCodeNotFound, "Product not found: "+item.ProductUUID)
		}
		if p.Status != ProductStatusActive {
			s.compensateAndFail(postReserveCtx, orderUUID, "Product unavailable: "+item.ProductUUID, SagaStepValidate)
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Product is unavailable: "+item.ProductUUID)
		}
	}

	// Resolve variant details (price, sku, title, image) when variant_uuid is supplied
	type resolvedVariantInfo struct {
		variantUUID  uuid.UUID
		variantTitle string
		price        float64
		sku          string
		imageURL     *string
	}
	resolvedVariants := make(map[int]resolvedVariantInfo)
	for i, item := range input.Items {
		if vUUID, hasVariant := parsedVariantUUIDs[i]; hasVariant {
			pUUID, _ := uuid.Parse(item.ProductUUID)
			variants, vErr := s.catalogPort.GetVariantsForCheckout(postReserveCtx, pUUID)
			if vErr != nil {
				logger.Log.Warn().Err(vErr).Str("product_uuid", item.ProductUUID).Msg("Failed to fetch product variants from catalog")
			}
			var matchedVariant *CheckoutVariantSnapshot
			for vi := range variants {
				if variants[vi].VariantUUID == vUUID {
					matchedVariant = &variants[vi]
					break
				}
			}
			if matchedVariant == nil {
				s.compensateAndFail(postReserveCtx, orderUUID, "Product variant not found or unavailable", SagaStepValidate)
				return nil, utils.NewError(utils.ErrCodeNotFound, "Product variant not found or unavailable")
			}
			resolvedVariants[i] = resolvedVariantInfo{
				variantUUID:  matchedVariant.VariantUUID,
				variantTitle: matchedVariant.Title,
				price:        matchedVariant.Price,
				sku:          matchedVariant.SKU,
				imageURL:     matchedVariant.ImageURL,
			}
		}
	}

	deductItems := make([]DeductItem, len(input.Items))
	sagaDeductItems := make([]SagaDeductItem, len(input.Items))
	priceInputs := make([]ItemPriceInput, len(input.Items))
	totalWeight := 0
	for i, item := range input.Items {
		p := productSnapshots[item.ProductUUID]
		price := p.Price
		name := p.ProductName
		if rv, ok := resolvedVariants[i]; ok {
			price = rv.price
			name = p.ProductName + " (" + rv.variantTitle + ")"
		}

		isFlash := false
		if meta, ok := flashLineMeta[i]; ok {
			isFlash = true
			price = meta.Price
		}

		itemWeight := p.Weight
		if itemWeight <= 0 {
			itemWeight = 250
		}
		totalWeight += itemWeight * int(item.Quantity)

		itemVariantUUID := ""
		if item.VariantUUID != nil {
			itemVariantUUID = strings.TrimSpace(*item.VariantUUID)
		}
		deductItems[i] = DeductItem{
			ProductUUID: item.ProductUUID,
			VariantUUID: itemVariantUUID,
			Quantity:    item.Quantity,
		}
		sagaDeductItems[i] = SagaDeductItem{
			ProductUUID: item.ProductUUID,
			VariantUUID: itemVariantUUID,
			ProductID:   p.ProductID,
			Quantity:    item.Quantity,
		}
		priceInputs[i] = ItemPriceInput{
			ProductID:   p.ProductID,
			ProductName: name,
			Price:       price,
			Quantity:    item.Quantity,
			IsFlashSale: isFlash,
		}
	}
	snapshot.DeductItems = sagaDeductItems

	// Pricing calculation
	ctxWithCust := WithOrderCustomer(postReserveCtx, user)

	// Server-side shipping fee calculation is mandatory whenever shippingValidator is wired.
	effectiveShippingFee := input.ShippingFee
	if s.shippingValidator != nil {
		if input.DistrictID == nil || *input.DistrictID <= 0 || input.WardCode == nil || strings.TrimSpace(*input.WardCode) == "" {
			s.compensateAndFail(postReserveCtx, orderUUID, "Shipping district_id and ward_code are required", SagaStepValidate)
			return nil, utils.NewError(utils.ErrCodeBadRequest, "Shipping district_id and ward_code are required")
		}
		provider := "ghn"
		if input.ShippingProvider != nil && strings.TrimSpace(*input.ShippingProvider) != "" {
			provider = *input.ShippingProvider
		}
		validatedFee, vErr := s.shippingValidator.ValidateOrCalculateShippingFee(
			postReserveCtx, provider, *input.DistrictID, strings.TrimSpace(*input.WardCode), totalWeight, 0, input.ShippingFee,
		)
		if vErr != nil {
			s.compensateAndFail(postReserveCtx, orderUUID, fmt.Sprintf("Shipping fee calculation failed: %v", vErr), SagaStepValidate)
			return nil, utils.WrapError(utils.ErrCodeServiceUnavailable, "Unable to calculate shipping fee, please try again", vErr)
		}
		effectiveShippingFee = validatedFee
	} else if effectiveShippingFee < 0 {
		effectiveShippingFee = 0
	}

	var couponLockKey string
	if input.CouponCode != nil && strings.TrimSpace(*input.CouponCode) != "" && s.cache != nil {
		cleanCouponCode := strings.ToUpper(strings.TrimSpace(*input.CouponCode))
		couponLockKey = fmt.Sprintf("lock:coupon:%s:%d", cleanCouponCode, user.UserID)
		acquired, lockErr := s.cache.SetNX(couponLockKey, "1", 10*time.Second)
		if lockErr != nil {
			logger.Log.Warn().Err(lockErr).Str("coupon_lock_key", couponLockKey).Msg("Failed to check coupon lock")
		} else if !acquired {
			s.compensateAndFail(postReserveCtx, orderUUID, "Coupon is currently being applied in another checkout request", SagaStepValidate)
			return nil, utils.NewError(utils.ErrCodeConflict, "Coupon is currently being applied in another checkout request")
		}
		defer func() {
			if couponLockKey != "" {
				_ = s.cache.Del(couponLockKey)
			}
		}()
	}

	pricingResult, err := s.pricingService.CalculateOrderTotals(ctxWithCust, priceInputs, input.CouponCode, user.UserID, effectiveShippingFee, time.Now())
	if err != nil {
		s.compensateAndFail(postReserveCtx, orderUUID, fmt.Sprintf("Pricing calculation failed: %v", err), SagaStepValidate)
		return nil, err
	}
	snapshot.AppliedCouponID = pricingResult.AppliedCouponID
	snapshot.AppliedCouponCode = pricingResult.AppliedCouponCode

	if postReserveCancel == nil {
		var cancel context.CancelFunc
		postReserveCtx, cancel = context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		postReserveCancel = cancel
		defer postReserveCancel()
	}

	// G4 FIX: Record intent checkpoint with items before initiating stock deduction side-effects
	if err := checkpoint(postReserveCtx, SagaStepReserveStock); err != nil {
		s.compensateAndFail(postReserveCtx, orderUUID, fmt.Sprintf("Failed to checkpoint before stock reservation: %v", err), SagaStepValidate)
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to checkpoint saga state", err)
	}

	/* ====================== STEP 3: RESERVE_STOCK ====================== */
	if err := s.stockPort.LockAndDeductStockWithRef(postReserveCtx, deductItems, orderUUID.String(), "order", &user.UserID, nil); err != nil {
		s.compensateAndFail(postReserveCtx, orderUUID, fmt.Sprintf("Stock deduction failed: %v", err), SagaStepReserveStock)
		return nil, err
	}
	snapshot.StockReserved = true

	_ = checkpoint(postReserveCtx, SagaStepReserveStock)

	/* ====================== STEP 3: APPLY_COUPON ====================== */
	if pricingResult.AppliedCouponID != nil && s.couponPort != nil {
		if err := s.couponPort.LockAndApplyCoupon(postReserveCtx, *pricingResult.AppliedCouponID, user.UserID, 0, &orderUUID); err != nil {
			s.compensateAndFail(postReserveCtx, orderUUID, fmt.Sprintf("Coupon application failed: %v", err), SagaStepApplyCoupon)
			return nil, err
		}
		snapshot.CouponApplied = true
		_ = checkpoint(postReserveCtx, SagaStepApplyCoupon)
	}

	/* ====================== STEP 4: PERSIST_ORDER & ATOMIC CONFIRM ====================== */
	var order sqlc.Order
	var purchasedProductIDs []int32
	var createdOrderItems []sqlc.GetOrderItemsByOrderIDRow

	err = s.txManager.WithTx(postReserveCtx, func(txCtx context.Context) error {
		tx, _ := db.GetTx(txCtx)

		// G1 FIX: Explicitly supply orderUUID to eliminate PersistedOrderUUID divergence
		createOrderParams := sqlc.CreateOrderParams{
			OrderUuid:            orderUUID,
			OrderNumber:          orderNumber,
			OrderUserID:          user.UserID,
			OrderUserUuid:        user.UserUuid,
			OrderCustomerName:    user.UserFullname,
			OrderCustomerEmail:   user.UserEmail,
			OrderShippingName:    input.ShippingName,
			OrderShippingPhone:   input.ShippingPhone,
			OrderShippingAddress: input.ShippingAddress,
			OrderShippingFee:     utils.FloatToNumeric(pricingResult.ShippingFee),
			OrderCouponID:        pricingResult.AppliedCouponID,
			OrderCouponCode:      pricingResult.AppliedCouponCode,
			OrderSubtotalAmount:  utils.FloatToNumeric(pricingResult.SubtotalAmount),
			OrderDiscountAmount:  utils.FloatToNumeric(pricingResult.DiscountAmount),
			OrderTotalAmount:     utils.FloatToNumeric(pricingResult.FinalTotalAmount),
			OrderPaymentMethod:   input.PaymentMethod,
			OrderPaymentStatus:   OrderPaymentStatusUnpaid,
			OrderNote:            &input.Note,
			OrderStatus:          OrderStatusPending,
		}

		createdOrder, err := s.orderStore.Create(txCtx, createOrderParams)
		if err != nil {
			return utils.WrapError(utils.ErrCodeInternal, "failed to create order", err)
		}
		order = createdOrder

		purchasedProductIDs = make([]int32, len(pricingResult.Items))
		purchasedProductUUIDStrings := make([]string, 0, len(pricingResult.Items))
		createdOrderItems = make([]sqlc.GetOrderItemsByOrderIDRow, len(pricingResult.Items))

		for i, item := range pricingResult.Items {
			origItem := input.Items[i]
			snap := productSnapshots[origItem.ProductUUID]
			purchasedProductIDs[i] = item.ProductID
			if snap.ProductUUID != uuid.Nil {
				purchasedProductUUIDStrings = append(purchasedProductUUIDStrings, snap.ProductUUID.String())
			}

			var variantUUID *uuid.UUID
			var variantTitle *string
			var flashSaleUUID *uuid.UUID
			itemImg := snap.ProductImageURL
			if rv, ok := resolvedVariants[i]; ok {
				variantUUID = &rv.variantUUID
				variantTitle = &rv.variantTitle
				if rv.imageURL != nil && *rv.imageURL != "" {
					itemImg = rv.imageURL
				}
			}
			if fm, ok := flashLineMeta[i]; ok {
				if parsedFS, fsParseErr := uuid.Parse(fm.SaleUUID); fsParseErr == nil {
					flashSaleUUID = &parsedFS
				}
			}

			createdItemParams := sqlc.CreateOrderItemParams{
				OrderItemOrderID:         order.OrderID,
				OrderItemProductID:       item.ProductID,
				OrderItemProductName:     item.ProductName,
				OrderItemPrice:           utils.FloatToNumeric(item.Price),
				OrderItemQuantity:        item.Quantity,
				OrderItemSubtotal:        utils.FloatToNumeric(item.Subtotal),
				OrderItemProductUuid:     snap.ProductUUID,
				OrderItemProductSlug:     snap.ProductSlug,
				OrderItemProductImageUrl: itemImg,
				OrderItemOrderUuid:       orderUUID,
				OrderItemVariantUuid:     variantUUID,
				OrderItemVariantTitle:    variantTitle,
				OrderItemFlashSaleUuid:   flashSaleUUID,
			}

			createdItem, err := s.orderItemStore.Create(txCtx, tx, createdItemParams)
			if err != nil {
				return utils.WrapError(utils.ErrCodeInternal, "failed to create order item", err)
			}

			orderItemUuid := createdItem.OrderItemUuid
			if orderItemUuid == uuid.Nil {
				orderItemUuid = uuid.New()
			}
			prodName := createdItem.OrderItemProductName
			if prodName == "" {
				prodName = item.ProductName
			}
			price := createdItem.OrderItemPrice
			if !price.Valid {
				price = createdItemParams.OrderItemPrice
			}
			qty := createdItem.OrderItemQuantity
			if qty == 0 {
				qty = item.Quantity
			}
			subtotal := createdItem.OrderItemSubtotal
			if !subtotal.Valid {
				subtotal = createdItemParams.OrderItemSubtotal
			}
			createdAt := createdItem.OrderItemCreatedAt
			if createdAt.IsZero() {
				createdAt = time.Now()
			}

			createdOrderItems[i] = sqlc.GetOrderItemsByOrderIDRow{
				OrderItemID:              createdItem.OrderItemID,
				OrderItemUuid:            orderItemUuid,
				OrderItemOrderID:         order.OrderID,
				OrderItemProductID:       item.ProductID,
				OrderItemProductName:     prodName,
				OrderItemPrice:           price,
				OrderItemQuantity:        qty,
				OrderItemSubtotal:        subtotal,
				OrderItemCreatedAt:       createdAt,
				OrderItemProductUuid:     snap.ProductUUID,
				OrderItemProductSlug:     snap.ProductSlug,
				OrderItemProductImageUrl: itemImg,
				OrderItemOrderUuid:       orderUUID,
				OrderItemVariantUuid:     variantUUID,
				OrderItemVariantTitle:    variantTitle,
				OrderItemFlashSaleUuid:   flashSaleUUID,
				ProductUuid:              snap.ProductUUID,
				ProductSlug:              snap.ProductSlug,
				ProductImageUrl:          itemImg,
			}
		}

		// Initial order tracking event
		createNote := "Order created and confirmed (Saga orchestrated)"
		_, err = s.trackingStore.InsertEvent(txCtx, tx, sqlc.InsertTrackingEventParams{
			EventOrderID: order.OrderID,
			EventStatus:  "pending",
			EventNote:    &createNote,
			EventSource:  "user",
		})
		if err != nil {
			return utils.WrapError(utils.ErrCodeInternal, "failed to insert tracking event", err)
		}

		// Enqueue OrderCreated outbox event atomically (G6 FIX: includes PurchasedItemUUIDs)
		if s.outboxStore != nil {
			outboxPayload := events.NewOrderCreatedEvent(
				uuid.New().String(),
				orderUUID.String(),
				order.OrderNumber,
				user.UserUuid.String(),
				order.OrderID,
				order.OrderUserID,
				utils.NumericToFloat(order.OrderTotalAmount),
				purchasedProductIDs,
			).WithItemUUIDs(purchasedProductUUIDStrings)
			items := make([]events.OrderCreatedItem, 0, len(createdOrderItems))
			for _, item := range createdOrderItems {
				var vStr *string
				if item.OrderItemVariantUuid != nil {
					s := item.OrderItemVariantUuid.String()
					vStr = &s
				}
				var fsStr *string
				if item.OrderItemFlashSaleUuid != nil {
					s := item.OrderItemFlashSaleUuid.String()
					fsStr = &s
				}
				items = append(items, events.OrderCreatedItem{
					ItemUUID:      item.OrderItemUuid.String(),
					ProductID:     item.OrderItemProductID,
					ProductUUID:   item.OrderItemProductUuid.String(),
					VariantUUID:   vStr,
					FlashSaleUUID: fsStr,
					ProductName:   item.OrderItemProductName,
					Price:         utils.NumericToFloat(item.OrderItemPrice),
					Quantity:      item.OrderItemQuantity,
					Subtotal:      utils.NumericToFloat(item.OrderItemSubtotal),
				})
			}
			outboxPayload = outboxPayload.WithItems(items).WithOrderAmounts(
				utils.NumericToFloat(order.OrderDiscountAmount),
				utils.NumericToFloat(order.OrderShippingFee),
				order.OrderCouponID,
				order.OrderPaymentMethod,
			)
			_, err = s.outboxStore.Insert(txCtx, tx, "order", orderUUID.String(), events.QueueOrderCreated, outboxPayload)
			if err != nil {
				return utils.WrapError(utils.ErrCodeInternal, "failed to record order outbox event", err)
			}
		}

		// G5 FIX: Atomic CAS Confirm INSIDE the same database transaction
		won, err := s.sagaRepo.Confirm(txCtx, tx, orderUUID)
		if err != nil {
			return utils.WrapError(utils.ErrCodeInternal, "failed to atomic confirm saga in tx", err)
		}
		if !won {
			return utils.NewError(utils.ErrCodeConflict, "saga already in terminal state or concurrent update conflict")
		}

		return nil
	})

	if err != nil {
		s.compensateAndFail(postReserveCtx, orderUUID, fmt.Sprintf("Order persistence failed: %v", err), SagaStepPersistOrder)
		return nil, err
	}

	// In-tx CAS Confirm already atomically transitions STARTED -> CONFIRMED inside the
	// order persistence transaction, so no post-confirm checkpoint is needed.

	// Việc dọn giỏ được chuyển giao hoàn toàn cho event OrderCreated -> OrderConsumer(cartService).

	InvalidateOrderCachesWithCache(s.cache, user.UserUuid)
	dto := v1dto.MapToOrderDTO(order, createdOrderItems)
	return &dto, nil
}

func (s *orderSagaOrchestrator) compensateAndFail(ctx context.Context, orderUUID uuid.UUID, reason string, failedStep string) {
	logger.Log.Warn().Str("order_uuid", orderUUID.String()).Str("failed_step", failedStep).Str("reason", reason).Msg("Saga checkout failed: initiating compensation")
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	compCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 10*time.Second)
	defer cancel()
	if compErr := s.CompensateSaga(compCtx, orderUUID, reason); compErr != nil {
		logger.Log.Error().Err(compErr).Str("order_uuid", orderUUID.String()).Msg("Saga compensation encountered failure, scheduled for retry")
	}
}

func (s *orderSagaOrchestrator) CompensateSaga(ctx context.Context, orderUUID uuid.UUID, failureReason string) error {
	baseCtx := ctx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	compCtx, cancel := context.WithTimeout(context.WithoutCancel(baseCtx), 10*time.Second)
	defer cancel()

	saga, err := s.sagaRepo.GetByOrderUUID(compCtx, orderUUID)
	if err != nil {
		return fmt.Errorf("failed to load saga state for compensation: %w", err)
	}

	//  If already CONFIRMED, do not compensate!
	if saga.State == SagaStateConfirmed {
		logger.Log.Info().Str("order_uuid", orderUUID.String()).Msg("Saga is already CONFIRMED, skipping compensation")
		return nil
	}

	if saga.State == SagaStateFailed || saga.State == SagaStateStuck {
		return nil
	}

	var snapshot SagaSnapshot
	if len(saga.Snapshot) > 0 {
		_ = json.Unmarshal(saga.Snapshot, &snapshot)
	}

	// CAS claim transition: STARTED -> COMPENSATING.
	// Note: In-tx CAS Confirm inside PERSIST_ORDER already guarantees CONFIRMED sagas never reach here.
	_, err = s.sagaRepo.ClaimForCompensation(compCtx, nil, orderUUID, &failureReason)
	if err != nil {
		logger.Log.Warn().Err(err).Str("order_uuid", orderUUID.String()).Msg("ClaimForCompensation CAS check")
	}

	var compErrors []string

	// 1. Compensate APPLY_COUPON -> Release coupon usage
	if (snapshot.CouponApplied || snapshot.AppliedCouponID != nil) && s.couponPort != nil {
		if snapshot.AppliedCouponID != nil {
			if err := s.couponPort.ReleaseCoupon(compCtx, *snapshot.AppliedCouponID, snapshot.OrderID, &orderUUID); err != nil {
				compErrors = append(compErrors, fmt.Sprintf("release_coupon: %v", err))
			}
		}
	}

	// 2. Compensate RESERVE_FLASH_SALE -> Idempotent Redis Lua release before stock restore
	if (snapshot.FlashSaleReserved || len(snapshot.FlashReservations) > 0) && s.flashSalePort != nil {
		if _, err := s.flashSalePort.ReleaseOrder(compCtx, orderUUID.String()); err != nil {
			compErrors = append(compErrors, fmt.Sprintf("release_flash_sale: %v", err))
		}
	}

	// 3. Compensate RESERVE_STOCK -> Restore stock (refType "order_cancel" avoids colliding with "order" deduction)
	if len(snapshot.DeductItems) > 0 && s.stockPort != nil {
		restoreItems := make([]RestoreItem, len(snapshot.DeductItems))
		for i, it := range snapshot.DeductItems {
			restoreItems[i] = RestoreItem{
				ProductID:   it.ProductID,
				ProductUUID: it.ProductUUID,
				VariantUUID: it.VariantUUID,
				Quantity:    it.Quantity,
			}
		}
		note := "Saga compensation for order " + orderUUID.String()
		if err := s.stockPort.RestoreStockWithRef(compCtx, restoreItems, orderUUID.String(), "order_cancel", &snapshot.UserID, &note); err != nil {
			compErrors = append(compErrors, fmt.Sprintf("restore_stock: %v", err))
		}
	}

	// 4. Update saga terminal state
	if len(compErrors) == 0 {
		_, err := s.sagaRepo.MarkFailed(compCtx, nil, orderUUID, &failureReason)
		return err
	}

	// Partial failure during compensation: schedule exponential retry (bounded by maxSagaCompensationAttempts -> STUCK)
	errSummary := fmt.Sprintf("%s | compensation_failures: %s", failureReason, strings.Join(compErrors, "; "))
	_, retryErr := s.sagaRepo.ScheduleRetry(compCtx, nil, orderUUID, &errSummary)
	if retryErr != nil {
		return fmt.Errorf("compensation failed (%s) and schedule retry failed: %w", errSummary, retryErr)
	}
	if saga.Attempts+1 >= maxSagaCompensationAttempts {
		logger.Log.Error().
			Str("order_uuid", orderUUID.String()).
			Str("failure_reason", errSummary).
			Int32("attempts", saga.Attempts+1).
			Msg("Saga compensation exceeded max attempts and transitioned to STUCK")
	}

	return fmt.Errorf("compensation incomplete, scheduled for retry: %s", errSummary)
}

func (s *orderSagaOrchestrator) fetchExistingOrderDTO(ctx context.Context, saga sqlc.OrderSaga) (*v1dto.OrderDTO, error) {
	targetUUID := saga.OrderUuid
	var targetID int32

	if len(saga.Snapshot) > 0 {
		var snapshot SagaSnapshot
		if err := json.Unmarshal(saga.Snapshot, &snapshot); err == nil {
			if snapshot.PersistedOrderUUID != nil && *snapshot.PersistedOrderUUID != uuid.Nil {
				targetUUID = *snapshot.PersistedOrderUUID
			}
			if snapshot.OrderID > 0 {
				targetID = snapshot.OrderID
			}
		}
	}

	orderRow, err := s.orderStore.GetByUUID(ctx, targetUUID)
	if err != nil && targetID > 0 {
		if rowByID, idErr := s.orderStore.GetByID(ctx, targetID); idErr == nil {
			orderRow = sqlc.GetOrderByUUIDRow{
				OrderID:              rowByID.OrderID,
				OrderUuid:            rowByID.OrderUuid,
				OrderNumber:          rowByID.OrderNumber,
				OrderUserID:          rowByID.OrderUserID,
				OrderUserUuid:        rowByID.OrderUserUuid,
				OrderCustomerName:    rowByID.OrderCustomerName,
				OrderCustomerEmail:   rowByID.OrderCustomerEmail,
				OrderShippingName:    rowByID.OrderShippingName,
				OrderShippingPhone:   rowByID.OrderShippingPhone,
				OrderShippingAddress: rowByID.OrderShippingAddress,
				OrderTotalAmount:     rowByID.OrderTotalAmount,
				OrderRefundedAmount:  rowByID.OrderRefundedAmount,
				OrderPaymentMethod:   rowByID.OrderPaymentMethod,
				OrderPaymentStatus:   rowByID.OrderPaymentStatus,
				OrderNote:            rowByID.OrderNote,
				OrderStatus:          rowByID.OrderStatus,
				OrderCancelledAt:     rowByID.OrderCancelledAt,
				OrderCreatedAt:       rowByID.OrderCreatedAt,
				OrderUpdatedAt:       rowByID.OrderUpdatedAt,
				OrderCouponID:        rowByID.OrderCouponID,
				OrderCouponCode:      rowByID.OrderCouponCode,
				OrderSubtotalAmount:  rowByID.OrderSubtotalAmount,
				OrderDiscountAmount:  rowByID.OrderDiscountAmount,
				OrderShippingFee:     rowByID.OrderShippingFee,
				UserUuid:             rowByID.UserUuid,
				UserFullname:         rowByID.UserFullname,
			}
			err = nil
		}
	}
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeNotFound, "order not found for idempotency key", err)
	}

	items, err := s.orderItemStore.GetByOrderID(ctx, orderRow.OrderID)
	if err != nil {
		return nil, utils.WrapError(utils.ErrCodeInternal, "failed to retrieve order items", err)
	}

	orderObj := sqlc.Order{
		OrderID:              orderRow.OrderID,
		OrderUuid:            orderRow.OrderUuid,
		OrderNumber:          orderRow.OrderNumber,
		OrderUserID:          orderRow.OrderUserID,
		OrderUserUuid:        orderRow.OrderUserUuid,
		OrderCustomerName:    orderRow.OrderCustomerName,
		OrderCustomerEmail:   orderRow.OrderCustomerEmail,
		OrderShippingName:    orderRow.OrderShippingName,
		OrderShippingPhone:   orderRow.OrderShippingPhone,
		OrderShippingAddress: orderRow.OrderShippingAddress,
		OrderTotalAmount:     orderRow.OrderTotalAmount,
		OrderRefundedAmount:  orderRow.OrderRefundedAmount,
		OrderPaymentMethod:   orderRow.OrderPaymentMethod,
		OrderPaymentStatus:   orderRow.OrderPaymentStatus,
		OrderNote:            orderRow.OrderNote,
		OrderStatus:          orderRow.OrderStatus,
		OrderCancelledAt:     orderRow.OrderCancelledAt,
		OrderCreatedAt:       orderRow.OrderCreatedAt,
		OrderUpdatedAt:       orderRow.OrderUpdatedAt,
		OrderCouponID:        orderRow.OrderCouponID,
		OrderCouponCode:      orderRow.OrderCouponCode,
		OrderSubtotalAmount:  orderRow.OrderSubtotalAmount,
		OrderDiscountAmount:  orderRow.OrderDiscountAmount,
		OrderShippingFee:     orderRow.OrderShippingFee,
	}

	dto := v1dto.MapToOrderDTO(orderObj, items)
	return &dto, nil
}
