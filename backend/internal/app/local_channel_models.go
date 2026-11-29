package app

import (
	"encoding/json"
	"strings"

	"infinite-canvas/backend/internal/beefapi"
	"infinite-canvas/backend/internal/model"
)

type localChannelModel struct {
	ChannelID        string
	BaseURL          string
	APIKey           string
	SecretKey        string
	APIFormat        string
	Headers          any
	Enabled          bool
	Model            string
	DisplayName      string
	Capability       string
	Protocol         string
	CapabilityConfig any
}

func (s *Service) localChannelModels() []localChannelModel {
	if s == nil || !s.IsLocalMode() {
		return nil
	}
	body, err := s.ReadLocalModelConfig()
	if err != nil || len(body) == 0 {
		return nil
	}
	return parseChannelModels(body)
}

// agentChannelModels 返回 Agent 可用的渠道模型。
//
// 本地/桌面形态读工作区快照；托管的 BYOK 形态读账号自己的加密渠道配置。
// 账号从未保存过配置时（首次启动、管理员）回落到平台快照，这与
// managedAgentProviderConfig 的取数规则保持一致。账号一旦保存过配置，
// 就不再回落：宁可让 Agent 报"模型不可用"，也不能把用户请求悄悄送到
// 另一个账号或平台的 Key 上。
func (s *Service) agentChannelModels(userID string) []localChannelModel {
	if s == nil {
		return nil
	}
	if s.IsLocalMode() {
		return s.localChannelModels()
	}
	if userID = strings.TrimSpace(userID); userID != "" {
		view, err := s.LoadUserModelConfig(userID)
		if err == nil && view != nil {
			raw, err := json.Marshal(view.Config)
			if err != nil {
				return nil
			}
			return parseChannelModels(raw)
		}
	}
	body, err := s.ReadLocalModelConfig()
	if err != nil || len(body) == 0 {
		return nil
	}
	return parseChannelModels(body)
}

// parseChannelModels 把渠道快照（平台或账号）展开成逐模型条目。
// 账号配置和本地配置共用同一份文档结构，因此只需要这一份解析。
func parseChannelModels(body []byte) []localChannelModel {
	var snapshot struct {
		Channels []struct {
			ID            string   `json:"id"`
			BaseURL       string   `json:"baseUrl"`
			APIKey        string   `json:"apiKey"`
			SecretKey     string   `json:"secretKey"`
			APIFormat     string   `json:"apiFormat"`
			Headers       any      `json:"headers"`
			Enabled       *bool    `json:"enabled"`
			Models        []string `json:"models"`
			ModelProfiles []struct {
				Model            string          `json:"model"`
				DisplayName      string          `json:"displayName"`
				Capability       string          `json:"capability"`
				Protocol         string          `json:"protocol"`
				CapabilityConfig json.RawMessage `json:"capabilityConfig"`
			} `json:"modelProfiles"`
		} `json:"channels"`
	}
	if json.Unmarshal(body, &snapshot) != nil {
		return nil
	}
	var result []localChannelModel
	for _, channel := range snapshot.Channels {
		enabled := channel.Enabled == nil || *channel.Enabled
		profiles := map[string]localChannelModel{}
		for _, profile := range channel.ModelProfiles {
			item := localChannelModel{
				ChannelID: channel.ID, BaseURL: channel.BaseURL,
				APIKey: channel.APIKey, SecretKey: channel.SecretKey,
				APIFormat: channel.APIFormat, Headers: channel.Headers,
				Enabled: enabled, Model: profile.Model,
				DisplayName: strings.TrimSpace(profile.DisplayName),
				Capability:  profile.Capability, Protocol: profile.Protocol,
			}
			if len(profile.CapabilityConfig) > 0 {
				var value any
				if json.Unmarshal(profile.CapabilityConfig, &value) == nil {
					item.CapabilityConfig = value
				}
			}
			profiles[profile.Model] = item
		}
		for _, name := range channel.Models {
			item := profiles[name]
			item.ChannelID = channel.ID
			item.BaseURL = channel.BaseURL
			item.APIKey = channel.APIKey
			item.SecretKey = channel.SecretKey
			item.APIFormat = channel.APIFormat
			item.Headers = channel.Headers
			item.Enabled = enabled
			item.Model = name
			if item.DisplayName == "" {
				item.DisplayName = name
			}
			result = append(result, item)
		}
	}
	return result
}

func (s *Service) localChannelModel(channelID, modelKey string) (localChannelModel, bool) {
	for _, item := range s.localChannelModels() {
		if item.ChannelID == channelID && item.Model == modelKey {
			return item, true
		}
	}
	return localChannelModel{}, false
}

// agentChannelModel 按模型名在"当前账号可见的渠道"里解析 BYOK 模型。
// 同名模型以配置里第一个可用渠道为准；不向调用方暴露渠道 ID。
func (s *Service) agentChannelModel(userID, modelKey string) (localChannelModel, bool) {
	modelKey = strings.TrimSpace(modelKey)
	for _, item := range s.agentChannelModels(userID) {
		if item.Model == modelKey {
			return item, true
		}
	}
	return localChannelModel{}, false
}

func (s *Service) localChannelModelListItems(intent *ModelRequestIntent) []map[string]any {
	return s.channelModelListItems(s.localChannelModels(), intent, false)
}

// hostedBYOKModelListItems 输出托管 BYOK 的媒体目录。
//
// 选择项只带模型名（byokModelKey），不带 channelId：generate_media 拿到后会
// 按账号配置组装成"自定义渠道"任务，从而走用户自己的 Key、平台不扣积分。
func (s *Service) hostedBYOKModelListItems(models []localChannelModel, intent *ModelRequestIntent) []map[string]any {
	return s.channelModelListItems(models, intent, true)
}

func (s *Service) channelModelListItems(models []localChannelModel, intent *ModelRequestIntent, byok bool) []map[string]any {
	items := []map[string]any{}
	for _, item := range models {
		if !item.Enabled || item.Model == "" || !cloudAgentGenerationModeSupported(normalizeCapability(item.Capability)) {
			continue
		}
		// BYOK 必须能真正出网：没有地址或没有任何密钥的渠道不列进目录。
		if byok && (strings.TrimSpace(item.BaseURL) == "" || (strings.TrimSpace(item.APIKey) == "" && strings.TrimSpace(item.SecretKey) == "")) {
			continue
		}
		if !byok && strings.TrimSpace(item.ChannelID) == "" {
			continue
		}
		if intent != nil && (item.Protocol == "" || (normalizeCapability(intent.Capability) != "" && normalizeCapability(item.Capability) != normalizeCapability(intent.Capability))) {
			continue
		}
		if intent != nil {
			cm := &model.ChannelModel{ModelKey: item.Model, Capability: item.Capability, Protocol: model.ChannelInterfaceType(item.Protocol), Enabled: true}
			if item.CapabilityConfig != nil {
				if raw, err := json.Marshal(item.CapabilityConfig); err == nil {
					cm.CapabilityConfigJSON = string(raw)
				}
			} else if defaults := DefaultModelCapabilityConfigForModel(item.Protocol, item.Model); defaults != nil {
				if raw, err := json.Marshal(defaults); err == nil {
					cm.CapabilityConfigJSON = string(raw)
				}
			}
			matched, err := s.channelModelMatchesIntent(cm, intent)
			if err != nil || !matched {
				continue
			}
		}
		var selection map[string]any
		if byok {
			selection = map[string]any{"byokModelKey": item.Model}
		} else {
			selection = map[string]any{"channelId": item.ChannelID, "channelModelKey": item.Model}
			if item.ChannelID == beefapi.ChannelID {
				selection["credentialRef"] = managedBeefAPIRef
			}
		}
		entry := map[string]any{"name": item.DisplayName, "capability": item.Capability, "selection": selection}
		// 没有显式能力配置时回落到协议默认值：目录与提交校验必须看到同一份
		// 规格，否则 Agent 只能猜画幅/时长，猜错一次就是一次失败任务。
		options := item.CapabilityConfig
		if options == nil {
			options = DefaultModelCapabilityConfigForModel(item.Protocol, item.Model)
		}
		if options != nil {
			entry["options"] = options
		}
		items = append(items, entry)
	}
	return items
}

func catalogModelName(raw any) string {
	item, _ := raw.(map[string]any)
	if item == nil {
		return ""
	}
	if name, _ := item["name"].(string); name != "" {
		return name
	}
	return ""
}

func coerceCatalogModels(value any) []map[string]any {
	switch typed := value.(type) {
	case []map[string]any:
		return append([]map[string]any{}, typed...)
	case []any:
		items := make([]map[string]any, 0, len(typed))
		for _, raw := range typed {
			item, _ := raw.(map[string]any)
			if item == nil {
				continue
			}
			items = append(items, item)
		}
		return items
	default:
		return []map[string]any{}
	}
}
