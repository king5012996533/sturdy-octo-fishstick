package app

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"

	"infinite-canvas/backend/internal/workspace"
)

// userChannelCredential 是用户自有渠道在服务端解析出的出网凭证。
type userChannelCredential struct {
	APIKey    string
	SecretKey string
}

// hydrateUserChannelSecrets 用账号已保存的真实密钥替换前端传来的脱敏占位符。
//
// BYOK 形态下前端拿到的是 "__BEEFTV_REDACTED__"：它足够让入口认出"这是自有渠道"，
// 但不能拿去调上游。任务入队时在这里换回真实 Key，再走既有的加密落库（
// protectTaskSecrets）和后续路由，执行阶段看到的就与本地直连时完全一致。
func (s *Service) hydrateUserChannelSecrets(userID string, input map[string]any) error {
	config, ok := input["config"].(map[string]any)
	if !ok {
		return nil
	}
	baseURL := strings.TrimSpace(stringValue(config["baseUrl"]))
	if baseURL == "" || strings.TrimSpace(stringValue(config["channelId"])) != "" {
		return nil
	}
	if strings.EqualFold(strings.TrimSpace(stringValue(config["credentialRef"])), managedBeefAPIRef) {
		return nil
	}
	apiKey := stringValue(config["apiKey"])
	secretKey := stringValue(config["secretKey"])
	if (apiKey != "" && apiKey != workspace.RedactedSecret) || (apiKey == "" && secretKey != "" && secretKey != workspace.RedactedSecret) {
		return nil
	}
	credential, err := s.resolveUserChannelCredential(userID, baseURL, stringValue(config["model"]))
	if err != nil {
		return err
	}
	if credential == nil {
		return nil
	}
	if apiKey == workspace.RedactedSecret || apiKey == "" {
		config["apiKey"] = credential.APIKey
	}
	if secretKey == workspace.RedactedSecret || secretKey == "" {
		config["secretKey"] = credential.SecretKey
	}
	return nil
}

// resolveChannelModelCatalogSecret 给"拉取模型"这条只读链路补上真实 Key。
//
// 与生成不同，这里的请求来自设置页，携带的同样是脱敏占位符；拿占位符调上游
// 只会得到 401，用户会误以为自己的地址填错了。
func (s *Service) resolveChannelModelCatalogSecret(userID string, input *ChannelModelsRequest) error {
	if input == nil || s == nil || s.IsLocalMode() {
		return nil
	}
	baseURL := strings.TrimSpace(input.BaseURL)
	if baseURL == "" || strings.TrimSpace(input.ChannelID) != "" || strings.EqualFold(strings.TrimSpace(input.CredentialRef), managedBeefAPIRef) {
		return nil
	}
	apiKey := strings.TrimSpace(input.APIKey)
	if apiKey != "" && apiKey != workspace.RedactedSecret {
		return nil
	}
	credential, err := s.resolveUserChannelCredential(userID, baseURL, "")
	if err != nil || credential == nil {
		return err
	}
	input.APIKey = credential.APIKey
	return nil
}

// ResolveCustomRelayCredential 给「自定义渠道中转」补上真正能出网的 Key。
//
// 这条链路和「拉取模型」的处境相同：BYOK 前端拿到的是脱敏占位符，直接转发只会
// 得到上游 401。服务端按 Base URL + 模型找回账号里保存的真实 Key 后再出网。
//
// X-Canvas-Upstream-Base-URL 来自浏览器，必须与目标上游同源才能参与解析，否则
// 就可能被构造请求诱导，把 A 渠道的 Key 发到 B 主机。找不到渠道时返回空串，由
// 调用方给出「缺少 API Key」的业务错误，而不是把占位符当密钥发出去。
func (s *Service) ResolveCustomRelayCredential(userID, targetURL, incomingAPIKey, baseURLHint string, body []byte) (string, error) {
	incoming := strings.TrimSpace(incomingAPIKey)
	if s == nil {
		return incoming, nil
	}

	// 托管 BeefAPI 的 Key 只在目标就是托管源时注入；普通自建渠道不能被它覆盖。
	if s.beefAPI != nil && s.beefAPI.HasManagedCredential() && sameCredentialOrigin(targetURL, s.beefAPI.Origin()) {
		credential, err := s.beefAPI.Resolve()
		if err != nil {
			return "", BadAuthRequest(err.Error())
		}
		if strings.TrimSpace(credential.APIKey) != "" {
			return credential.APIKey, nil
		}
		return "", BadAuthRequest("托管渠道凭据为空，请重新连接 BeefAPI")
	}

	if incoming != "" && incoming != workspace.RedactedSecret {
		return incoming, nil
	}

	model := relayRequestModel(body)
	for _, baseURL := range relayChannelBaseCandidates(targetURL, baseURLHint) {
		credential, err := s.resolveUserChannelCredential(userID, baseURL, model)
		if err != nil {
			return "", err
		}
		if credential != nil && strings.TrimSpace(credential.APIKey) != "" {
			return credential.APIKey, nil
		}
	}

	// 桌面/本地形态仍允许从本地配置里的旧 BeefAPI 渠道取 Key。
	apiKey, baseURL, _, _, err := s.lookupBeefAPICredential()
	if err == nil && apiKey != "" && sameCredentialOrigin(targetURL, baseURL) {
		return apiKey, nil
	}
	if incoming == workspace.RedactedSecret {
		return "", Unauthorized("该渠道缺少可用的 API Key，请在设置里重新填写并保存")
	}
	return incoming, nil
}

func relayRequestModel(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var payload struct {
		Model string `json:"model"`
	}
	if json.Unmarshal(body, &payload) != nil {
		return ""
	}
	return strings.TrimSpace(payload.Model)
}

func relayChannelBaseCandidates(targetURL, hint string) []string {
	hint = strings.TrimSpace(hint)
	if hint != "" && sameCredentialOrigin(targetURL, hint) {
		return []string{hint}
	}
	parsed, err := url.Parse(strings.TrimSpace(targetURL))
	if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") {
		return nil
	}
	origin := parsed.Scheme + "://" + parsed.Host
	return []string{origin, origin + "/v1"}
}

// resolveUserChannelCredential 在账号自己的配置里按地址找渠道。
//
// 自有渠道的任务里没有系统 channelId（带上它就会被当成系统渠道），只能按 Base URL
// 定位。同地址挂了多个渠道时用模型归属消歧；仍然分不清就报错，绝不猜一个 Key 去调
// 别人的上游。
func (s *Service) resolveUserChannelCredential(userID, baseURL, model string) (*userChannelCredential, error) {
	userID = strings.TrimSpace(userID)
	if s == nil || s.repo == nil || userID == "" || s.IsLocalMode() {
		return nil, nil
	}
	enabled, err := s.FeatureEnabled(FeatureCustomChannels)
	if err != nil || !enabled {
		return nil, err
	}
	view, err := s.LoadUserModelConfig(userID)
	if err != nil || view == nil {
		return nil, err
	}
	target := normalizeChannelBaseURL(baseURL)
	requestedModel := strings.TrimSpace(model)
	if index := strings.LastIndex(requestedModel, "::"); index >= 0 {
		requestedModel = strings.TrimSpace(requestedModel[index+2:])
	}
	var matches []map[string]any
	for _, raw := range channelList(view.Config) {
		if normalizeChannelBaseURL(stringValue(raw["baseUrl"])) != target {
			continue
		}
		matches = append(matches, raw)
	}
	if len(matches) == 0 {
		return nil, nil
	}
	if len(matches) > 1 && requestedModel != "" {
		narrowed := matches[:0]
		for _, raw := range matches {
			if channelHasModel(raw, requestedModel) {
				narrowed = append(narrowed, raw)
			}
		}
		if len(narrowed) > 0 {
			matches = narrowed
		}
	}
	if len(matches) > 1 {
		return nil, errors.New("同一地址下配置了多个渠道，无法确定使用哪个密钥，请在设置里重新选择模型")
	}
	apiKey := stringValue(matches[0]["apiKey"])
	if apiKey == "" || apiKey == workspace.RedactedSecret {
		return nil, errors.New("该渠道缺少 API Key，请在设置里重新填写并保存")
	}
	return &userChannelCredential{APIKey: apiKey, SecretKey: stringValue(matches[0]["secretKey"])}, nil
}

func channelList(config map[string]any) []map[string]any {
	raw, _ := config["channels"].([]any)
	channels := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if channel, ok := item.(map[string]any); ok {
			channels = append(channels, channel)
		}
	}
	return channels
}

func channelHasModel(channel map[string]any, model string) bool {
	models, _ := channel["models"].([]any)
	for _, item := range models {
		if strings.EqualFold(strings.TrimSpace(stringValue(item)), model) {
			return true
		}
	}
	return false
}

func normalizeChannelBaseURL(value string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(value), "/"))
}
