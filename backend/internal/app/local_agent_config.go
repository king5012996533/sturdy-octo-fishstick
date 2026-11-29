package app

import (
	"encoding/json"
	"strings"
)

// localAgentProviderConfig resolves Agent models from the desktop-owned
// snapshot. It deliberately never accepts provider credentials from an Agent
// HTTP request.
func (s *Service) localAgentProviderConfig(modelName string) (map[string]any, bool) {
	if !s.IsLocalMode() || strings.TrimSpace(modelName) == "" {
		return nil, false
	}
	body, err := s.ReadLocalModelConfig()
	if err != nil || len(body) == 0 {
		return nil, false
	}
	return parseAgentProviderConfig(body, modelName)
}

// managedAgentProviderConfig 解析 Agent 可用的受管渠道配置。
//
// 本地模式读工作区快照；托管模式读账号级服务端配置（加密落库）。两者文档
// 结构一致，因此共用同一段解析。托管模式必须走服务端配置：Agent 在服务端
// 持久执行，拿不到浏览器里的密钥。
func (s *Service) managedAgentProviderConfig(userID, modelName string) (map[string]any, bool) {
	modelName = strings.TrimSpace(modelName)
	if modelName == "" {
		return nil, false
	}
	if s.IsLocalMode() {
		return s.localAgentProviderConfig(modelName)
	}
	// 账号自己配过渠道就以账号为准：账号配置里找不到该模型时直接失败，
	// 不静默改用平台渠道，避免同一个模型名把用户请求送到另一家上游。
	if userID = strings.TrimSpace(userID); userID != "" {
		view, err := s.LoadUserModelConfig(userID)
		if err != nil {
			return nil, false
		}
		if view != nil {
			raw, err := json.Marshal(view.Config)
			if err != nil {
				return nil, false
			}
			return parseAgentProviderConfig(raw, modelName)
		}
	}
	// 从未配置过账号渠道的用户（含管理员）走平台渠道：这与
	// /api/workspace/model-config 的 builtin+local 一致，生成任务同样计入积分。
	body, err := s.ReadLocalModelConfig()
	if err != nil || len(body) == 0 {
		return nil, false
	}
	return parseAgentProviderConfig(body, modelName)
}

// parseAgentProviderConfig 从渠道快照里挑出承载 modelName 的可用渠道。
func parseAgentProviderConfig(body []byte, modelName string) (map[string]any, bool) {
	var snapshot struct {
		Channels []struct {
			ID            string   `json:"id"`
			BaseURL       string   `json:"baseUrl"`
			APIKey        string   `json:"apiKey"`
			SecretKey     string   `json:"secretKey"`
			APIFormat     string   `json:"apiFormat"`
			InterfaceType string   `json:"interfaceType"`
			Headers       any      `json:"headers"`
			Enabled       bool     `json:"enabled"`
			Models        []string `json:"models"`
			ModelProfiles []struct {
				Model            string          `json:"model"`
				Protocol         string          `json:"protocol"`
				CapabilityConfig json.RawMessage `json:"capabilityConfig"`
			} `json:"modelProfiles"`
		} `json:"channels"`
	}
	if json.Unmarshal(body, &snapshot) != nil {
		return nil, false
	}
	for _, channel := range snapshot.Channels {
		if !channel.Enabled {
			continue
		}
		found := false
		for _, item := range channel.Models {
			if item == modelName {
				found = true
				break
			}
		}
		if !found {
			continue
		}
		config := map[string]any{"model": modelName, "baseUrl": channel.BaseURL, "apiKey": channel.APIKey, "secretKey": channel.SecretKey, "apiFormat": channel.APIFormat, "interfaceType": channel.InterfaceType, "headers": channel.Headers}
		for _, profile := range channel.ModelProfiles {
			if profile.Model != modelName {
				continue
			}
			if profile.Protocol != "" {
				config["interfaceType"] = profile.Protocol
			}
			if len(profile.CapabilityConfig) != 0 {
				var value any
				if json.Unmarshal(profile.CapabilityConfig, &value) == nil {
					config["capabilityConfig"] = value
				}
			}
			break
		}
		return config, strings.TrimSpace(channel.BaseURL) != "" && strings.TrimSpace(channel.APIKey) != ""
	}
	return nil, false
}
