package routes

import (
	"goshop/services/catalog/internal/handler"

	"github.com/gin-gonic/gin"
)

func RegisterRoutes(r *gin.Engine, h *handler.CatalogHandler, flashSaleHandlers ...*handler.FlashSaleHandler) {
	var fsh *handler.FlashSaleHandler
	if len(flashSaleHandlers) > 0 {
		fsh = flashSaleHandlers[0]
	}

	// Flash Sales (public + admin)
	if fsh != nil {
		pubFS := r.Group("/api/v1/flash-sales")
		{
			pubFS.GET("/active", fsh.GetActiveFlashSale)
		}

		adminFS := r.Group("/api/v1/admin/flash-sales")
		{
			adminFS.GET("", fsh.ListFlashSales)
			adminFS.POST("", fsh.CreateFlashSale)
			adminFS.PATCH("/:uuid", fsh.UpdateFlashSale)
			adminFS.POST("/:uuid/resync", fsh.ResyncFlashSaleRedis)
			adminFS.DELETE("/:uuid", fsh.DeleteFlashSale)
		}
	}

	// Admin Categories
	adminCat := r.Group("/api/v1/admin/categories")
	{
		adminCat.GET("/:uuid", h.GetCategoryByUUID)
		adminCat.POST("", h.CreateCategory)
		adminCat.PUT("/:uuid", h.UpdateCategory)
		adminCat.DELETE("/:uuid", h.SoftDeleteCategory)
		adminCat.POST("/:uuid/restore", h.RestoreCategory)
		adminCat.DELETE("/:uuid/trash", h.TrashCategory)
	}

	// Admin Products
	adminProd := r.Group("/api/v1/admin/products")
	{
		adminProd.GET("/:uuid", h.GetProductByUUID)
		adminProd.POST("", h.CreateProduct)
		adminProd.PUT("/:uuid", h.UpdateProduct)
		adminProd.DELETE("/:uuid", h.SoftDeleteProduct)
		adminProd.POST("/:uuid/restore", h.RestoreProduct)
		adminProd.DELETE("/:uuid/trash", h.TrashProduct)
		adminProd.POST("/import-csv", h.ImportProductsCSV)
		// Variant CRUD (admin)
		adminProd.GET("/:uuid/variants", h.ListVariants)
		adminProd.POST("/:uuid/variants", h.CreateVariant)
		adminProd.PUT("/:uuid/variants/:variantUUID", h.UpdateVariant)
		adminProd.DELETE("/:uuid/variants/:variantUUID", h.DeleteVariant)
	}

	// Public Categories
	pubCat := r.Group("/api/v1/categories")
	{
		pubCat.GET("", h.GetAllCategories)
		pubCat.GET("/tree", h.GetCategoryTree)
		pubCat.GET("/:slug", h.GetCategoryBySlug)
		pubCat.GET("/:slug/facets", h.GetCategoryFacets)
	}

	// Public Products
	pubProd := r.Group("/api/v1/products")
	{
		pubProd.GET("", h.GetAllProducts)
		// /products/search is intentionally absent: the API gateway proxies that
		// path to the recommendations service (hybrid keyword + vector search).
		// register it here and Gin matches this route before the gateway's
		// NoRoute dispatch, so search silently answers keyword-only.
		pubProd.GET("/suggest", h.SuggestProducts)
		pubProd.GET("/suggestions", h.SuggestProducts)
		pubProd.GET("/:slug", h.GetProductBySlug)
		pubProd.GET("/uuid/:uuid", h.GetProductByUUID)
		// Variants (public, active-only by default)
		pubProd.GET("/uuid/:uuid/variants", h.ListVariants)
	}

	// Public FAQs
	pubFAQ := r.Group("/api/v1/faqs")
	{
		pubFAQ.GET("", h.ListFAQs)
		pubFAQ.GET("/search", h.SearchFAQs)
	}

	r.GET("/health", func(c *gin.Context) {
		c.JSON(200, gin.H{"status": "ok", "service": "catalog"})
	})
}
