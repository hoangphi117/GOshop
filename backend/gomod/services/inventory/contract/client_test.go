package contract_test

import (
	"context"
	"net"
	"testing"

	"goshop/services/inventory/contract"
	"goshop/services/inventory/internal/dto"
	inventorygrpc "goshop/services/inventory/internal/grpc"
	inventoryv1 "goshop/shared/proto/inventory/v1"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/test/bufconn"
)

type mockInventoryService struct {
	deductFunc        func(ctx context.Context, items []dto.DeductItem, refID string, refType string, actorID *int32, actorUUID *string, note *string) (map[string]dto.ItemStockDTO, error)
	restoreFunc       func(ctx context.Context, items []dto.RestoreItem, refID string, refType string, actorID *int32, actorUUID *string, note *string) error
	getStockFn        func(ctx context.Context, productUUIDs []string, productIDs []int32) ([]dto.ItemStockDTO, error)
	getVariantStockFn func(ctx context.Context, variantUUIDs []string) ([]dto.ItemStockDTO, error)
	adjustFn          func(ctx context.Context, actorUUID *uuid.UUID, actorName *string, input dto.AdjustStockInput) (*dto.StockMovementDTO, error)
	listMoveFn        func(ctx context.Context, params dto.GetStockMovementsParam) ([]dto.StockMovementDTO, int64, error)
	listLowStockFn    func(ctx context.Context, threshold, limit int32) ([]dto.ItemStockDTO, int64, error)
}

func (m *mockInventoryService) LockAndDeductStockWithRef(ctx context.Context, items []dto.DeductItem, refID string, refType string, actorID *int32, actorUUID *string, note *string) (map[string]dto.ItemStockDTO, error) {
	if m.deductFunc != nil {
		return m.deductFunc(ctx, items, refID, refType, actorID, actorUUID, note)
	}
	res := make(map[string]dto.ItemStockDTO)
	for _, it := range items {
		res[it.ProductUUID] = dto.ItemStockDTO{
			ProductUUID:       it.ProductUUID,
			Quantity:          50,
			AvailableQuantity: 50,
		}
	}
	return res, nil
}

func (m *mockInventoryService) RestoreStockWithRef(ctx context.Context, items []dto.RestoreItem, refID string, refType string, actorID *int32, actorUUID *string, note *string) error {
	if m.restoreFunc != nil {
		return m.restoreFunc(ctx, items, refID, refType, actorID, actorUUID, note)
	}
	return nil
}

func (m *mockInventoryService) GetStock(ctx context.Context, productUUIDs []string, productIDs []int32) ([]dto.ItemStockDTO, error) {
	if m.getStockFn != nil {
		return m.getStockFn(ctx, productUUIDs, productIDs)
	}
	res := make([]dto.ItemStockDTO, 0)
	for _, u := range productUUIDs {
		res = append(res, dto.ItemStockDTO{
			ProductUUID:       u,
			Quantity:          100,
			AvailableQuantity: 100,
		})
	}
	return res, nil
}

func (m *mockInventoryService) GetVariantStock(ctx context.Context, variantUUIDs []string) ([]dto.ItemStockDTO, error) {
	if m.getVariantStockFn != nil {
		return m.getVariantStockFn(ctx, variantUUIDs)
	}
	res := make([]dto.ItemStockDTO, 0, len(variantUUIDs))
	for _, vu := range variantUUIDs {
		v := vu
		res = append(res, dto.ItemStockDTO{
			VariantUUID:       &v,
			Quantity:          25,
			AvailableQuantity: 25,
		})
	}
	return res, nil
}

func (m *mockInventoryService) AdjustStock(ctx context.Context, actorUUID *uuid.UUID, actorName *string, input dto.AdjustStockInput) (*dto.StockMovementDTO, error) {
	if m.adjustFn != nil {
		return m.adjustFn(ctx, actorUUID, actorName, input)
	}
	return &dto.StockMovementDTO{
		MovementUUID:   uuid.NewString(),
		ProductUUID:    input.ProductUUID,
		QuantityChange: input.QuantityChange,
		StockBefore:    10,
		StockAfter:     10 + input.QuantityChange,
	}, nil
}

func (m *mockInventoryService) ListStockMovements(ctx context.Context, params dto.GetStockMovementsParam) ([]dto.StockMovementDTO, int64, error) {
	if m.listMoveFn != nil {
		return m.listMoveFn(ctx, params)
	}
	return nil, 0, nil
}

func setupTestServer(t *testing.T, svc *mockInventoryService) (contract.InventoryClient, func()) {
	lis := bufconn.Listen(1024 * 1024)
	server := grpc.NewServer()
	inventoryv1.RegisterInventoryServiceServer(server, inventorygrpc.NewInventoryGRPCServer(svc))

	go func() {
		_ = server.Serve(lis)
	}()

	conn, err := grpc.NewClient("passthrough://bufnet",
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			return lis.Dial()
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	require.NoError(t, err)

	client := contract.NewGRPCInventoryClientWithConn(conn)

	cleanup := func() {
		_ = client.Close()
		server.GracefulStop()
		_ = lis.Close()
	}

	return client, cleanup
}

func TestInventoryContract_ReserveStock(t *testing.T) {
	mockSvc := &mockInventoryService{}
	client, cleanup := setupTestServer(t, mockSvc)
	defer cleanup()

	targetUUID := uuid.NewString()

	resp, err := client.ReserveStock(context.Background(), contract.ReserveStockInput{
		Items: []contract.StockItem{
			{ProductUUID: targetUUID, Quantity: 2},
		},
		ReferenceID:   "order-123",
		ReferenceType: "order",
	})

	require.NoError(t, err)
	assert.Len(t, resp, 1)
	assert.Equal(t, targetUUID, resp[0].ProductUUID)
}

func TestInventoryContract_ReleaseStock(t *testing.T) {
	mockSvc := &mockInventoryService{}
	client, cleanup := setupTestServer(t, mockSvc)
	defer cleanup()

	err := client.ReleaseStock(context.Background(), contract.ReleaseStockInput{
		Items: []contract.StockItem{
			{ProductUUID: uuid.NewString(), Quantity: 2},
		},
		ReferenceID:   "order-123",
		ReferenceType: "order",
	})

	require.NoError(t, err)
}

func TestInventoryContract_GetStock(t *testing.T) {
	mockSvc := &mockInventoryService{}
	client, cleanup := setupTestServer(t, mockSvc)
	defer cleanup()

	targetUUID := uuid.NewString()
	resp, err := client.GetStock(context.Background(), []string{targetUUID}, nil)

	require.NoError(t, err)
	assert.Len(t, resp, 1)
	assert.Equal(t, targetUUID, resp[0].ProductUUID)
	assert.Equal(t, int32(100), resp[0].Quantity)
}

// TestInventoryContract_AdjustStockIdempotencyFields verifies the hand-mapped
// reference_id and target_quantity fields survive the gRPC round-trip, so the
// catalog create-product retry and absolute-set paths work as designed.
func TestInventoryContract_AdjustStockIdempotencyFields(t *testing.T) {
	var seen dto.AdjustStockInput
	mockSvc := &mockInventoryService{
		adjustFn: func(_ context.Context, _ *uuid.UUID, _ *string, input dto.AdjustStockInput) (*dto.StockMovementDTO, error) {
			seen = input
			return &dto.StockMovementDTO{MovementUUID: uuid.NewString(), ProductUUID: input.ProductUUID}, nil
		},
	}
	client, cleanup := setupTestServer(t, mockSvc)
	defer cleanup()

	ref := "initial-stock-ref-1"
	_, err := client.AdjustStock(context.Background(), contract.AdjustStockInput{
		ProductUUID:    uuid.NewString(),
		QuantityChange: 7,
		ChangeType:     "INITIAL_STOCK",
		ReferenceID:    &ref,
	})
	require.NoError(t, err)
	require.NotNil(t, seen.ReferenceID)
	assert.Equal(t, ref, *seen.ReferenceID)

	target := int32(42)
	_, err = client.AdjustStock(context.Background(), contract.AdjustStockInput{
		ProductUUID:    uuid.NewString(),
		ChangeType:     "MANUAL_ADJUSTMENT",
		TargetQuantity: &target,
	})
	require.NoError(t, err)
	require.NotNil(t, seen.TargetQuantity)
	assert.Equal(t, target, *seen.TargetQuantity)
	assert.Nil(t, seen.ReferenceID)

	// Absent optional fields must stay nil, not zero.
	_, err = client.AdjustStock(context.Background(), contract.AdjustStockInput{
		ProductUUID:    uuid.NewString(),
		QuantityChange: 1,
		ChangeType:     "RESTOCK",
	})
	require.NoError(t, err)
	assert.Nil(t, seen.ReferenceID)
	assert.Nil(t, seen.TargetQuantity)
}

func (m *mockInventoryService) ListLowStockProducts(ctx context.Context, threshold, limit int32) ([]dto.ItemStockDTO, int64, error) {
	if m.listLowStockFn != nil {
		return m.listLowStockFn(ctx, threshold, limit)
	}
	return []dto.ItemStockDTO{}, 0, nil
}
