//go:build unit

package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func newPassthroughHeaderTestAccount(passthrough bool, headers any) *Account {
	account := newAnthropicAPIKeyPassthroughAccountForBetaTest()
	if !passthrough {
		account.Extra = map[string]any{}
	}
	if headers != nil {
		account.Credentials[credKeyPassthroughRequestHeaders] = headers
	}
	return account
}

func TestAccountAllowsClientRequestHeader(t *testing.T) {
	configured := newPassthroughHeaderTestAccount(true, []any{"X-End-User-Email"})
	require.True(t, configured.AllowsClientRequestHeader("x-end-user-email"))
	require.True(t, configured.AllowsClientRequestHeader("anthropic-beta"), "固定白名单仍然放行")
	require.False(t, configured.AllowsClientRequestHeader("x-other"))

	unconfigured := newPassthroughHeaderTestAccount(true, nil)
	require.False(t, unconfigured.AllowsClientRequestHeader("x-end-user-email"))

	oauth := newPassthroughHeaderTestAccount(true, []string{"x-end-user-email"})
	oauth.Type = AccountTypeOAuth
	require.False(t, oauth.AllowsClientRequestHeader("x-end-user-email"), "非 api_key 账号不透传")

	malformed := newPassthroughHeaderTestAccount(true, "x-end-user-email")
	require.False(t, malformed.AllowsClientRequestHeader("x-end-user-email"), "格式不对按未配置处理")

	var nilAccount *Account
	require.False(t, nilAccount.AllowsClientRequestHeader("x-end-user-email"))
	require.True(t, nilAccount.AllowsClientRequestHeader("anthropic-beta"))
}

func TestNormalizePassthroughRequestHeaderCredentials(t *testing.T) {
	creds := map[string]any{credKeyPassthroughRequestHeaders: []any{" X-End-User-Email ", "x-end-user-email", ""}}
	require.NoError(t, NormalizePassthroughRequestHeaderCredentials(creds))
	require.Equal(t, []string{"x-end-user-email"}, creds[credKeyPassthroughRequestHeaders])

	require.NoError(t, NormalizePassthroughRequestHeaderCredentials(map[string]any{}))
	require.NoError(t, NormalizePassthroughRequestHeaderCredentials(nil))

	for name, raw := range map[string]any{
		"not array":     "x-end-user-email",
		"not string":    []any{1},
		"blocked auth":  []any{"Authorization"},
		"blocked key":   []any{"x-api-key"},
		"invalid chars": []any{"x end user"},
	} {
		err := NormalizePassthroughRequestHeaderCredentials(map[string]any{credKeyPassthroughRequestHeaders: raw})
		require.Error(t, err, name)
	}

	tooMany := make([]any, 0, maxPassthroughRequestHeaders+1)
	for i := 0; i <= maxPassthroughRequestHeaders; i++ {
		tooMany = append(tooMany, "x-h"+string(rune('a'+i)))
	}
	require.Error(t, NormalizePassthroughRequestHeaderCredentials(map[string]any{credKeyPassthroughRequestHeaders: tooMany}))
}

func TestBuildAnthropicAPIKeyRequest_ForwardsConfiguredPassthroughHeader(t *testing.T) {
	gin.SetMode(gin.TestMode)
	build := func(account *Account) *http.Request {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
		c.Request.Header.Set("X-End-User-Email", "yaoxiaogang@g7.com.cn")
		svc := &GatewayService{cfg: &config.Config{}}
		req, _, err := svc.buildUpstreamRequestAnthropicAPIKeyPassthrough(
			context.Background(), c, account,
			[]byte(`{"model":"claude-haiku-4-5","messages":[]}`), "token",
		)
		require.NoError(t, err)
		return req
	}

	for _, passthrough := range []bool{true, false} {
		configured := build(newPassthroughHeaderTestAccount(passthrough, []string{"x-end-user-email"}))
		require.Equal(t, "yaoxiaogang@g7.com.cn", getHeaderRaw(configured.Header, "x-end-user-email"),
			"anthropic_passthrough=%v 时应透传已配置的请求头", passthrough)

		unconfigured := build(newPassthroughHeaderTestAccount(passthrough, nil))
		require.Empty(t, getHeaderRaw(unconfigured.Header, "x-end-user-email"),
			"anthropic_passthrough=%v 时未配置的请求头应丢弃", passthrough)
	}
}
