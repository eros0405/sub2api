//go:build unit

package routes

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/server/middleware"
	"github.com/Wei-Shaw/sub2api/internal/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

type keyOwnerUsers struct {
	service.UserRepository
	lookedUp int64
}

func (u *keyOwnerUsers) GetByID(_ context.Context, id int64) (*service.User, error) {
	u.lookedUp = id
	if id == 99 {
		return nil, service.ErrUserNotFound
	}
	return &service.User{ID: id, Status: service.StatusActive}, nil
}

type keyOwnerKeys struct {
	service.APIKeyRepository
	created *service.APIKey
}

func (r *keyOwnerKeys) Create(_ context.Context, key *service.APIKey) error {
	r.created = key
	return nil
}

func TestAPIKeyCreateOwner(t *testing.T) {
	for _, tc := range []struct {
		name, role, adminKey, field string
		status                      int
		owner                       int64
	}{
		{"default self", "user", "", "", 200, 7},
		{"explicit self", "user", "", ",\"user_id\":7", 200, 7},
		{"user denied", "user", "", ",\"user_id\":12", 403, 0},
		{"observer denied", "observer", "", ",\"user_id\":12", 403, 0},
		{"MCP denied", "mcp", "", ",\"user_id\":12", 403, 0},
		{"admin JWT", "admin", "", ",\"user_id\":12", 200, 12},
		{"admin key", "", "valid", ",\"user_id\":12", 200, 12},
		{"invalid key", "admin", "invalid", ",\"user_id\":12", 401, 0},
		{"zero", "admin", "", ",\"user_id\":0", 400, 0},
		{"missing user", "admin", "", ",\"user_id\":99", 404, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			users, keys := &keyOwnerUsers{}, &keyOwnerKeys{}
			svc := service.NewAPIKeyService(keys, users, nil, nil, nil, nil, &config.Config{})
			router := gin.New()
			setActor := func(c *gin.Context, role string) {
				c.Set(string(middleware.ContextKeyUser), middleware.AuthSubject{UserID: 7})
				c.Set(string(middleware.ContextKeyUserRole), role)
				c.Next()
			}
			jwt := func(c *gin.Context) {
				if tc.role == "" {
					c.AbortWithStatus(401)
					return
				}
				if tc.role == "mcp" {
					c.Set("auth_method", service.AuditAuthMethodMCPOAuth)
					setActor(c, service.RoleAdmin)
					return
				}
				setActor(c, tc.role)
			}
			admin := func(c *gin.Context) {
				if c.GetHeader("x-api-key") != "valid" {
					c.AbortWithStatus(401)
					return
				}
				c.Set("auth_method", service.AuditAuthMethodAdminAPIKey)
				setActor(c, service.RoleAdmin)
			}
			var extra any
			audit := func(c *gin.Context) { c.Next(); extra, _ = c.Get("audit_extra") }
			RegisterUserRoutes(router.Group("/api/v1"), &handler.Handlers{APIKey: handler.NewAPIKeyHandler(svc)}, jwt, admin, audit, nil, nil)
			req := httptest.NewRequest("POST", "/api/v1/keys", strings.NewReader("{\"name\":\"fixture\""+tc.field+"}"))
			req.Header.Set("x-api-key", tc.adminKey)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			if tc.owner == 0 {
				require.Nil(t, keys.created)
				return
			}
			require.NotNil(t, keys.created)
			require.Equal(t, tc.owner, keys.created.UserID)
			require.Equal(t, tc.owner, users.lookedUp)
			if tc.owner != 7 {
				require.Equal(t, map[string]any{"target_user_id": tc.owner}, extra)
			}
			if tc.adminKey != "" {
				req = httptest.NewRequest("GET", "/api/v1/keys", nil)
				req.Header.Set("x-api-key", tc.adminKey)
				rec = httptest.NewRecorder()
				router.ServeHTTP(rec, req)
				require.Equal(t, 401, rec.Code)
			}
		})
	}
}
