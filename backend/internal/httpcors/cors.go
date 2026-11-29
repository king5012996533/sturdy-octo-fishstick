// Package httpcors 提供浏览器前后端分离部署时共用的 CORS 策略。
//
// 托管入口与自托管入口共用同一份实现，避免两套允许名单规则随版本漂移。
package httpcors

import (
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/gin-gonic/gin"
)

const allowedHeaders = "Accept, Content-Type, Authorization, X-Requested-With, X-Canvas-Scene, X-Idempotency-Key, X-Canvas-Trace-ID, X-Canvas-Upstream-URL, X-Canvas-Upstream-Format, X-Canvas-Upstream-Base-URL"

const allowedMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"

// Policy 是一次解析后的允许来源集合。零值表示"未配置"：只放行同源与本机地址。
type Policy struct {
	origins  map[string]struct{}
	allowAny bool
}

// Middleware 读取 CANVAS_CORS_ORIGINS 并返回 Gin 中间件。
func Middleware() (gin.HandlerFunc, error) {
	policy, err := ParsePolicy(os.Getenv("CANVAS_CORS_ORIGINS"))
	if err != nil {
		return nil, err
	}
	return func(c *gin.Context) {
		origin := strings.TrimSpace(c.GetHeader("Origin"))
		if origin != "" && !Allowed(policy, requestHostOf(c.Request), origin) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"code": http.StatusForbidden, "data": nil, "msg": "不允许的跨域来源"})
			return
		}
		if origin != "" {
			c.Header("Access-Control-Allow-Origin", origin)
			c.Header("Access-Control-Allow-Credentials", "true")
			c.Header("Vary", "Origin, Access-Control-Request-Method, Access-Control-Request-Headers")
		}
		c.Header("Access-Control-Allow-Headers", allowedHeaders)
		c.Header("Access-Control-Expose-Headers", "X-Request-ID, X-Canvas-Trace-ID, X-Diagnostic-Bundle-ID, X-Diagnostic-Schema-Version")
		c.Header("Access-Control-Allow-Methods", allowedMethods)
		c.Header("Access-Control-Max-Age", "86400")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}, nil
}

// AllowedFromEnv 用当前环境变量重新解析允许来源后判断一次请求。
func AllowedFromEnv(request *http.Request, origin string) bool {
	policy, err := ParsePolicy(os.Getenv("CANVAS_CORS_ORIGINS"))
	if err != nil {
		return false
	}
	return Allowed(policy, requestHostOf(request), origin)
}

func requestHostOf(request *http.Request) string {
	requestHost := request.Host
	if forwardedHost := strings.TrimSpace(request.Header.Get("X-Forwarded-Host")); forwardedHost != "" {
		requestHost = strings.TrimSpace(strings.Split(forwardedHost, ",")[0])
	}
	return requestHost
}

// Allowed 判断 origin 是否允许来自 requestHost 的页面。
func Allowed(policy Policy, requestHost string, origin string) bool {
	normalizedOrigin, err := NormalizeOrigin(origin)
	if err != nil {
		return false
	}
	parsed, err := url.Parse(normalizedOrigin)
	if err != nil {
		return false
	}
	if strings.EqualFold(parsed.Host, strings.TrimSpace(requestHost)) {
		return true
	}
	if policy.allowAny {
		return true
	}
	if _, ok := policy.origins[normalizedOrigin]; ok {
		return true
	}
	if len(policy.origins) > 0 {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return (host == "localhost" || host == "127.0.0.1" || host == "::1") && (parsed.Scheme == "http" || parsed.Scheme == "https")
}

// ParsePolicy 解析逗号分隔的允许来源；空值表示只允许同源与本机调试地址。
func ParsePolicy(raw string) (Policy, error) {
	policy := Policy{origins: make(map[string]struct{})}
	for _, value := range strings.Split(raw, ",") {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if value == "*" {
			policy.allowAny = true
			continue
		}
		normalized, err := NormalizeOrigin(value)
		if err != nil {
			return Policy{}, err
		}
		policy.origins[normalized] = struct{}{}
	}
	return policy, nil
}

// HasOrigin 报告解析结果里是否包含某个规范化来源。
func (p Policy) HasOrigin(origin string) bool {
	_, ok := p.origins[origin]
	return ok
}

// NormalizeOrigin 把配置值规范成 scheme://host[:port]，拒绝路径、查询与用户信息。
func NormalizeOrigin(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errEmptyOrigin
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", errInvalidOrigin
	}
	if parsed.Path != "" && parsed.Path != "/" || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", errOriginHasPath
	}
	return strings.ToLower(parsed.Scheme) + "://" + strings.ToLower(parsed.Host), nil
}

type corsError string

func (e corsError) Error() string { return string(e) }

const (
	errEmptyOrigin   corsError = "origin is empty"
	errInvalidOrigin corsError = "origin must be an http or https origin"
	errOriginHasPath corsError = "origin must not contain a path, query, or fragment"
)
