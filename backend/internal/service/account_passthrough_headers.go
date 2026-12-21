package service

import (
	"net/http"
	"strings"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// 账号级入站请求头透传（passthrough request headers）。
//
// 网关转发时只放行固定白名单 allowedHeaders 里的客户端请求头。管理员可以在 api_key 账号的
// credentials.passthrough_request_headers 列出额外放行的请求头名，例如下游网关写入的终端
// 用户身份 x-end-user-email，让它原样到达上游（如 kiro.rs 按用户选分组）。
//
// 不变式：
//   - 只对 api_key 账号生效。官方订阅等其它类型账号即使配置了也不放行，避免内部身份外泄。
//   - 不能放行认证、连接控制、会话隔离等请求头（与请求头覆写共用 headerOverrideBlockedNames）。
//   - 只放行客户端原值，不做改写；同名的请求头覆写（header_overrides）仍在其后生效。
//
// @author wangzhong
const (
	credKeyPassthroughRequestHeaders = "passthrough_request_headers"
	maxPassthroughRequestHeaders     = 16
)

// AllowsClientRequestHeader 判断客户端请求头（小写名）能否转发给上游：
// 固定白名单命中，或本账号配置了透传该请求头。
func (a *Account) AllowsClientRequestHeader(lowerKey string) bool {
	if allowedHeaders[lowerKey] {
		return true
	}
	if a == nil || a.Type != AccountTypeAPIKey || a.Credentials == nil {
		return false
	}
	for _, name := range passthroughHeaderNames(a.Credentials[credKeyPassthroughRequestHeaders]) {
		if name == lowerKey {
			return true
		}
	}
	return false
}

// passthroughHeaderNames 从 credentials 原始值解析请求头名列表（小写、去空白）。
// 应用路径对格式不对的存量值按"未配置"处理，不报错。
func passthroughHeaderNames(raw any) []string {
	var items []string
	switch v := raw.(type) {
	case []string:
		items = v
	case []any:
		items = make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok {
				items = append(items, s)
			}
		}
	default:
		return nil
	}
	names := make([]string, 0, len(items))
	for _, item := range items {
		if name := strings.ToLower(strings.TrimSpace(item)); name != "" {
			names = append(names, name)
		}
	}
	return names
}

// NormalizePassthroughRequestHeaderCredentials 校验并原地规范化透传请求头配置。
// 供账号创建/更新/批量更新的保存路径调用；未携带该字段时为 no-op。
func NormalizePassthroughRequestHeaderCredentials(credentials map[string]any) error {
	if credentials == nil {
		return nil
	}
	raw, ok := credentials[credKeyPassthroughRequestHeaders]
	if !ok || raw == nil {
		return nil
	}
	var items []any
	switch v := raw.(type) {
	case []any:
		items = v
	case []string:
		items = make([]any, len(v))
		for i, s := range v {
			items[i] = s
		}
	default:
		return infraerrors.New(http.StatusBadRequest, "INVALID_PASSTHROUGH_HEADERS",
			"passthrough_request_headers must be an array of header names")
	}

	normalized := make([]string, 0, len(items))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		s, isString := item.(string)
		if !isString {
			return infraerrors.New(http.StatusBadRequest, "INVALID_PASSTHROUGH_HEADERS",
				"passthrough_request_headers items must be strings")
		}
		name := strings.ToLower(strings.TrimSpace(s))
		if name == "" {
			continue
		}
		if !isValidPassthroughHeaderName(name) {
			return infraerrors.Newf(http.StatusBadRequest, "INVALID_PASSTHROUGH_HEADERS",
				"invalid header name %q", s)
		}
		if _, blocked := headerOverrideBlockedNames[name]; blocked {
			return infraerrors.Newf(http.StatusBadRequest, "INVALID_PASSTHROUGH_HEADERS",
				"header %q cannot be passed through", name)
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		normalized = append(normalized, name)
	}
	if len(normalized) > maxPassthroughRequestHeaders {
		return infraerrors.Newf(http.StatusBadRequest, "INVALID_PASSTHROUGH_HEADERS",
			"passthrough_request_headers supports at most %d entries", maxPassthroughRequestHeaders)
	}
	credentials[credKeyPassthroughRequestHeaders] = normalized
	return nil
}

// isValidPassthroughHeaderName 只接受 RFC 7230 token 字符，长度与请求头覆写一致。
func isValidPassthroughHeaderName(name string) bool {
	if len(name) == 0 || len(name) > maxHeaderOverrideNameLength {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0:
		default:
			return false
		}
	}
	return true
}
