package handler

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	catalogdto "goshop/services/catalog/internal/dto"
	"goshop/services/catalog/internal/service"
	"goshop/shared/pkg/utils"
	"goshop/shared/pkg/validation"
)

const flashSaleActiveCacheControl = "public, max-age=5, stale-while-revalidate=15"

// FlashSaleHandler exposes public and admin Flash Sale HTTP endpoints on the catalog service.
type FlashSaleHandler struct {
	svc service.FlashSaleService
}

func NewFlashSaleHandler(svc service.FlashSaleService) *FlashSaleHandler {
	return &FlashSaleHandler{svc: svc}
}

// GetActiveFlashSale godoc
// @Summary      Get active flash sale
// @Description  Retrieve the currently active flash sale campaign and items with live remaining counts
// @Tags         Flash Sales
// @Produce      json
// @Success      200 {object} utils.APIResponse{data=catalogdto.ActiveFlashSaleDTO}
// @Router       /flash-sales/active [get]
func (h *FlashSaleHandler) GetActiveFlashSale(c *gin.Context) {
	if h.svc == nil {
		c.Header("Cache-Control", flashSaleActiveCacheControl)
		utils.ResponseSuccess(c, http.StatusOK, "No active flash sale", nil)
		return
	}

	active, err := h.svc.GetActiveFlashSale(c.Request.Context())
	if err != nil {
		utils.ResponseError(c, err)
		return
	}

	c.Header("Cache-Control", flashSaleActiveCacheControl)
	if active == nil {
		utils.ResponseSuccess(c, http.StatusOK, "No active flash sale", nil)
		return
	}
	utils.ResponseSuccess(c, http.StatusOK, "Active flash sale retrieved successfully", active)
}

// ListFlashSales godoc
// @Summary      List flash sales (Admin)
// @Description  List flash sale campaigns with optional status filter
// @Tags         Admin - Flash Sales
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        status query string false "Campaign status" Enums(scheduled, active, ended, cancelled)
// @Param        page query int false "Page number" default(1)
// @Param        limit query int false "Items per page" default(20)
// @Success      200 {object} utils.APIResponse{data=[]catalogdto.FlashSaleDTO}
// @Router       /admin/flash-sales [get]
func (h *FlashSaleHandler) ListFlashSales(c *gin.Context) {
	var query catalogdto.ListFlashSalesQuery
	if err := c.ShouldBindQuery(&query); err != nil {
		utils.ResponseValidator(c, validation.HandleValidationErrors(err))
		return
	}
	if query.Page <= 0 {
		query.Page = 1
	}
	if query.Limit <= 0 {
		query.Limit = 20
	}

	sales, total, err := h.svc.ListFlashSales(c.Request.Context(), query)
	if err != nil {
		utils.ResponseError(c, err)
		return
	}

	pagination := utils.NewPagination(query.Page, query.Limit, int32(total))
	utils.ResponseSuccess(c, http.StatusOK, "Flash sales retrieved successfully", map[string]any{
		"data":       sales,
		"pagination": pagination,
	})
}

// CreateFlashSale godoc
// @Summary      Create flash sale (Admin)
// @Description  Create a new scheduled or active flash sale campaign and pre-warm Redis
// @Tags         Admin - Flash Sales
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        body body catalogdto.CreateFlashSaleInput true "Flash sale creation payload"
// @Success      201 {object} utils.APIResponse{data=catalogdto.FlashSaleDTO}
// @Router       /admin/flash-sales [post]
func (h *FlashSaleHandler) CreateFlashSale(c *gin.Context) {
	var input catalogdto.CreateFlashSaleInput
	if err := c.ShouldBindJSON(&input); err != nil {
		utils.ResponseValidator(c, validation.HandleValidationErrors(err))
		return
	}

	created, err := h.svc.CreateFlashSale(c.Request.Context(), input)
	if err != nil {
		utils.ResponseError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusCreated, "Flash sale created successfully", created)
}

// UpdateFlashSale godoc
// @Summary      Update or cancel flash sale (Admin)
// @Description  Edit a scheduled flash sale or cancel any non-ended campaign
// @Tags         Admin - Flash Sales
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        uuid path string true "Flash Sale UUID"
// @Param        body body catalogdto.UpdateFlashSaleInput true "Flash sale update payload"
// @Success      200 {object} utils.APIResponse{data=catalogdto.FlashSaleDTO}
// @Router       /admin/flash-sales/{uuid} [patch]
func (h *FlashSaleHandler) UpdateFlashSale(c *gin.Context) {
	saleUUID, err := uuid.Parse(c.Param("uuid"))
	if err != nil {
		utils.ResponseError(c, utils.NewError(utils.ErrCodeBadRequest, "Invalid flash sale UUID"))
		return
	}

	var input catalogdto.UpdateFlashSaleInput
	if err := c.ShouldBindJSON(&input); err != nil {
		utils.ResponseValidator(c, validation.HandleValidationErrors(err))
		return
	}

	updated, err := h.svc.UpdateFlashSale(c.Request.Context(), saleUUID, input)
	if err != nil {
		utils.ResponseError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Flash sale updated successfully", updated)
}

// ResyncFlashSaleRedis godoc
// @Summary      Resync flash sale Redis stock (Admin)
// @Description  Rebuild Redis flash sale keys from Postgres ledger (quota - sold)
// @Tags         Admin - Flash Sales
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        uuid path string true "Flash Sale UUID"
// @Success      200 {object} utils.APIResponse{data=catalogdto.FlashSaleDTO}
// @Router       /admin/flash-sales/{uuid}/resync [post]
func (h *FlashSaleHandler) ResyncFlashSaleRedis(c *gin.Context) {
	saleUUID, err := uuid.Parse(c.Param("uuid"))
	if err != nil {
		utils.ResponseError(c, utils.NewError(utils.ErrCodeBadRequest, "Invalid flash sale UUID"))
		return
	}

	resynced, err := h.svc.ResyncFlashSaleRedis(c.Request.Context(), saleUUID)
	if err != nil {
		utils.ResponseError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Flash sale Redis resynced successfully", resynced)
}

// DeleteFlashSale godoc
// @Summary      Delete scheduled flash sale (Admin)
// @Description  Delete a scheduled flash sale that has zero orders
// @Tags         Admin - Flash Sales
// @Produce      json
// @Security     BearerAuth
// @Security     ApiKeyAuth
// @Param        uuid path string true "Flash Sale UUID"
// @Success      200 {object} utils.APIResponse
// @Router       /admin/flash-sales/{uuid} [delete]
func (h *FlashSaleHandler) DeleteFlashSale(c *gin.Context) {
	saleUUID, err := uuid.Parse(c.Param("uuid"))
	if err != nil {
		utils.ResponseError(c, utils.NewError(utils.ErrCodeBadRequest, "Invalid flash sale UUID"))
		return
	}

	if err := h.svc.DeleteFlashSale(c.Request.Context(), saleUUID); err != nil {
		utils.ResponseError(c, err)
		return
	}

	utils.ResponseSuccess(c, http.StatusOK, "Flash sale deleted successfully", nil)
}
