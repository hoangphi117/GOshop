package handler

import (
	"net/http"

	inventorydto "goshop/services/inventory/internal/dto"
	"goshop/services/inventory/internal/service"
	"goshop/shared/pkg/middleware"
	"goshop/shared/pkg/utils"
	"goshop/shared/pkg/validation"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

type InventoryHandler struct {
	svc service.InventoryService
}

func NewInventoryHandler(svc service.InventoryService) *InventoryHandler {
	return &InventoryHandler{svc: svc}
}

// GetStockMovements godoc
// @Summary      Get stock movement history
// @Description  Retrieve paginated stock movement audit trail with filters (Admin/Warehouse)
// @Tags         Admin - Inventory
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        query query inventorydto.GetStockMovementsParam false "Filter params"
// @Success      200 {object} utils.APIResponse{data=[]inventorydto.StockMovementDTO}
// @Failure      400 {object} utils.ErrorResponse
// @Failure      401 {object} utils.ErrorResponse
// @Router       /admin/inventory/movements [get]
func (h *InventoryHandler) GetStockMovements(ctx *gin.Context) {
	var params inventorydto.GetStockMovementsParam
	if err := ctx.ShouldBindQuery(&params); err != nil {
		utils.ResponseValidator(ctx, validation.HandleValidationErrors(err))
		return
	}

	movements, total, err := h.svc.ListStockMovements(ctx.Request.Context(), params)
	if err != nil {
		utils.ResponseError(ctx, err)
		return
	}

	limit := params.Limit
	if limit < 1 || limit > 100 {
		limit = 10
	}
	page := params.Page
	if page < 1 {
		page = 1
	}

	paginationResponse := utils.NewPaginationResponse(movements, int32(page), int32(limit), int32(total))
	utils.ResponseSuccess(ctx, http.StatusOK, "Stock movements retrieved", paginationResponse)
}

// AdjustStock godoc
// @Summary      Adjust product stock
// @Description  Manually add or deduct inventory with reason/audit note (Admin/Warehouse)
// @Tags         Admin - Inventory
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        body body inventorydto.AdjustStockInput true "Stock adjustment payload"
// @Success      200 {object} utils.APIResponse
// @Failure      400 {object} utils.ErrorResponse
// @Failure      401 {object} utils.ErrorResponse
// @Router       /admin/inventory/adjust [post]
func (h *InventoryHandler) AdjustStock(ctx *gin.Context) {
	var actorUUID *uuid.UUID
	if userUUID, err := middleware.GetUserUUID(ctx); err == nil && userUUID != uuid.Nil {
		actorUUID = &userUUID
	}

	var input inventorydto.AdjustStockInput
	if err := ctx.ShouldBindJSON(&input); err != nil {
		utils.ResponseValidator(ctx, validation.HandleValidationErrors(err))
		return
	}

	movement, err := h.svc.AdjustStock(ctx.Request.Context(), actorUUID, nil, input)
	if err != nil {
		utils.ResponseError(ctx, err)
		return
	}

	utils.ResponseSuccess(ctx, http.StatusOK, "Stock adjusted successfully", movement)
}

func (h *InventoryHandler) GetStock(ctx *gin.Context) {
	variantUUIDs := ctx.QueryArray("variant_uuids")
	if len(variantUUIDs) > 0 {
		stocks, err := h.svc.GetVariantStock(ctx.Request.Context(), variantUUIDs)
		if err != nil {
			utils.ResponseError(ctx, err)
			return
		}
		utils.ResponseSuccess(ctx, http.StatusOK, "Variant stock retrieved successfully", stocks)
		return
	}
	productUUIDs := ctx.QueryArray("product_uuids")
	stocks, err := h.svc.GetStock(ctx.Request.Context(), productUUIDs, nil)
	if err != nil {
		utils.ResponseError(ctx, err)
		return
	}
	utils.ResponseSuccess(ctx, http.StatusOK, "Stock retrieved successfully", stocks)
}
