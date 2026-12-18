//go:build unit

package routes

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/handler"
	"github.com/Wei-Shaw/sub2api/internal/pkg/adminaccess"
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

type keyOwnerGroups struct{ service.GroupRepository }

func (keyOwnerGroups) GetByID(_ context.Context, id int64) (*service.Group, error) {
	return &service.Group{ID: id, Status: service.StatusActive, IsExclusive: id == 10}, nil
}

type keyOwnerAdmins struct{ scopedRouteUsers }

func (r *keyOwnerAdmins) GetFirstAdmin(ctx context.Context) (*service.User, error) {
	return r.GetByID(ctx, 9)
}

func (*keyOwnerAdmins) UpdateUserLastActiveAt(context.Context, int64, time.Time) error { return nil }

type keyOwnerSettings struct{ service.SettingRepository }

func (keyOwnerSettings) GetValue(_ context.Context, name string) (string, error) {
	if name == service.SettingKeyAdminAPIKey {
		return "fixture-global", nil
	}
	return "false", nil
}

func TestAPIKeyCreateOwner(t *testing.T) {
	gin.SetMode(gin.TestMode)
	users, keys := &keyOwnerUsers{}, &keyOwnerKeys{}
	svc := service.NewAPIKeyService(keys, users, keyOwnerGroups{}, nil, nil, nil, &config.Config{})
	admins := service.NewUserService(&keyOwnerAdmins{}, nil, nil, nil)
	settings := service.NewSettingService(keyOwnerSettings{}, nil)
	scoped := &scopedRouteKeys{}
	settings.SetScopedAdminKeyRepository(scoped)
	full, _, err := settings.CreateScopedAdminKey(context.Background(), service.ScopedAdminKeyInput{Name: "fixture", Enabled: true, ConfirmFullAccess: true, Policy: adminaccess.Policy{FullAccess: true}}, 9)
	require.NoError(t, err)
	authService := service.NewAuthService(nil, nil, nil, nil, &config.Config{JWT: config.JWTConfig{Secret: "key-owner-fixture", ExpireHour: 1}}, nil, nil, nil, nil, nil, nil, nil, nil)
	actor, err := admins.GetByID(context.Background(), 9)
	require.NoError(t, err)
	token, err := authService.GenerateToken(context.Background(), actor)
	require.NoError(t, err)
	auth := middleware.NewAdminAuthMiddleware(authService, admins, settings, nil)
	jwt := middleware.NewJWTAuthMiddleware(authService, admins, settings, nil)
	router := gin.New()
	h := &handler.Handlers{Admin: &handler.AdminHandlers{}, APIKey: handler.NewAPIKeyHandler(svc)}
	audit := func(c *gin.Context) { c.Next() }
	RegisterAdminRoutes(router.Group("/api/v1"), h, auth, audit, policyStepUp, nil, nil)
	RegisterUserRoutes(router.Group("/api/v1"), h, jwt, audit, nil, nil)
	const path = "/api/v1/admin/users/2/api-keys"
	const self = "/api/v1/keys"
	const body = `{"name":"fixture","group_id":9}`
	for _, tc := range []struct {
		name, path, credential, body string
		status                       int
		owner                        int64
	}{
		{"full scoped", path, full, body, 200, 2},
		{"global", path, "fixture-global", body, 200, 2},
		{"admin JWT", path, token, body, 200, 2},
		{"restricted", path, full, body, 403, 0},
		{"conflicting body", path, full, `{"name":"fixture","user_id":3}`, 400, 0},
		{"forbidden group", path, full, `{"name":"fixture","group_id":10}`, 403, 0},
		{"invalid owner", "/api/v1/admin/users/0/api-keys", full, body, 400, 0},
		{"missing user", "/api/v1/admin/users/99/api-keys", full, body, 404, 0},
		{"self JWT", self, token, body, 200, 9},
		{"self rejects global", self, "fixture-global", body, 401, 0},
		{"self rejects scoped", self, full, body, 401, 0},
		{"self rejects delegation", self, token, `{"name":"fixture","user_id":2}`, 400, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scoped.item.Policy.FullAccess = tc.name != "restricted"
			keys.created = nil
			req := httptest.NewRequest("POST", tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			if tc.credential == token {
				req.Header.Set("Authorization", "Bearer "+token)
			} else {
				req.Header.Set("x-api-key", tc.credential)
			}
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
			require.Equal(t, int64(9), *keys.created.GroupID)
			require.Contains(t, rec.Body.String(), keys.created.Key)
			if tc.path == path {
				require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
			}
		})
	}
}
