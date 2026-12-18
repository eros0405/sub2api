package middleware

import (
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/service"

	"github.com/gin-gonic/gin"
)

func AdminComplianceGuard(settingService *service.SettingService) gin.HandlerFunc {
	return func(c *gin.Context) {
		if _, observer := service.ObserverGroupIDs(c.Request.Context()); observer {
			c.Next()
			return
		}
		if isAdminComplianceBypassPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		if RequireAdminCompliance(c, settingService) {
			c.Next()
		}
	}
}

// RequireAdminCompliance also guards admin-only actions on self-service endpoints.
func RequireAdminCompliance(c *gin.Context, settingService *service.SettingService) bool {
	if settingService == nil {
		return true
	}
	subject, ok := GetAuthSubjectFromContext(c)
	if !ok {
		AbortWithError(c, http.StatusUnauthorized, "UNAUTHORIZED", "Authorization required")
		return false
	}

	acknowledged, err := settingService.IsAdminComplianceAcknowledged(c.Request.Context(), subject.UserID)
	if err != nil {
		AbortWithError(c, http.StatusInternalServerError, "INTERNAL_ERROR", "Internal server error")
		return false
	}
	if acknowledged {
		return true
	}

	c.JSON(http.StatusLocked, gin.H{
		"code":    "ADMIN_COMPLIANCE_ACK_REQUIRED",
		"message": "administrator compliance acknowledgement is required",
		"metadata": gin.H{
			"version":          service.AdminComplianceVersion,
			"document_path_zh": service.AdminComplianceDocumentPathZH,
			"document_path_en": service.AdminComplianceDocumentPathEN,
			"document_url_zh":  service.AdminComplianceDocumentURLZH,
			"document_url_en":  service.AdminComplianceDocumentURLEN,
		},
	})
	c.Abort()
	return false
}

func isAdminComplianceBypassPath(path string) bool {
	path = strings.TrimSpace(path)
	return path == "/api/v1/admin/compliance" || strings.HasPrefix(path, "/api/v1/admin/compliance/")
}
