package handler

import (
	"github.com/ProTrack-Solutions/protrack-api/internal/adapters/http/middleware"
	"github.com/gin-gonic/gin"
)

func (h *Handler) RegisterRoutes(r *gin.RouterGroup) {
	platform := r.Group("/platform")
	platform.Use(middleware.PlatformAuthMiddleware(h.jwtManager, h.blacklist))
	platform.Use(middleware.RequireRole("SUPER_ADMIN"))

	companies := platform.Group("/companies")
	{
		companies.GET("", h.ListCompanies)
		companies.POST("", h.CreateCompany)
		companies.GET("/count", h.CountCompanies)
		companies.POST("/status", h.SetCompanyStatus)
		companies.GET("/:id", h.GetCompany)
		companies.PUT("/:id", h.UpdateCompany)
		companies.DELETE("/:id", h.DeleteCompany)
		companies.GET("/:id/users", h.ListCompanyUsers)
		companies.GET("/:id/usage", h.CompanyUsage)
		companies.GET("/:id/invoices", h.ListCompanyInvoices)
		companies.GET("/:id/subscription", h.GetCompanySubscription)
		companies.PUT("/:id/subscription/plan", h.ChangeCompanyPlan)
		companies.POST("/:id/subscription/cancel", h.CancelCompanySubscription)
		companies.POST("/:id/subscription/extend", h.ExtendCompanySubscription)
	}

	platform.GET("/subscriptions", h.ListSubscriptions)

	users := platform.Group("/users")
	{
		users.GET("", h.ListUsers)
		users.GET("/count", h.CountUsers)
		users.GET("/:id", h.GetUser)
		users.PUT("/:id", h.UpdateUser)
		users.DELETE("/:id", h.DeleteUser)
		users.PUT("/:id/status", h.SetUserStatus)
		users.PUT("/:id/role", h.SetUserRole)
		users.POST("/:id/revoke-sessions", h.RevokeUserSessions)
		users.POST("/:id/password-reset", h.SendPasswordReset)
	}

	admins := platform.Group("/admins")
	{
		admins.GET("", h.ListAdmins)
		admins.POST("", h.CreateAdmin)
		admins.PUT("/:id/status", h.SetAdminStatus)
	}

	announcements := platform.Group("/announcements")
	{
		announcements.GET("", h.ListAnnouncements)
		announcements.POST("", h.CreateAnnouncement)
		announcements.DELETE("/:id", h.DeleteAnnouncement)
	}

	platform.GET("/audit-log", h.ListAuditLog)
}
