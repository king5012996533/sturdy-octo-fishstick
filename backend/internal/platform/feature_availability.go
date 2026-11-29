package platform

import (
	"encoding/json"
	"errors"
	"infinite-canvas/backend/internal/kernel"
	"os"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

const featureAvailabilitySettingKey = "feature_availability"

const (
	FeatureShortDrama            = "shortDrama"
	FeatureTaskCenter            = "taskCenter"
	FeatureCustomChannels        = "customChannels"
	FeatureFrontendModels        = "frontendModels"
	FeaturePluginCenter          = "pluginCenter"
	FeatureSystemPlugins         = "systemPluginsVisibleToUsers"
	FeatureTimelineTranscription = "timelineTranscription"
)

type FeatureAvailability struct {
	ShortDramaEnabled            bool `json:"shortDramaEnabled"`
	TaskCenterEnabled            bool `json:"taskCenterEnabled"`
	CustomChannelsEnabled        bool `json:"customChannelsEnabled"`
	FrontendModelsEnabled        bool `json:"frontendModelsEnabled"`
	PluginCenterEnabled          bool `json:"pluginCenterEnabled"`
	SystemPluginsVisibleToUsers  bool `json:"systemPluginsVisibleToUsers"`
	TimelineTranscriptionEnabled bool `json:"timelineTranscriptionEnabled"`
}

type PublicFeatureAvailability struct {
	FeatureAvailability
	Configured bool      `json:"configured"`
	UpdatedBy  string    `json:"updatedBy,omitempty"`
	UpdatedAt  time.Time `json:"updatedAt,omitempty"`
	// HostedUpgradeURL 只来自部署环境，不落库：同一份代码既能给免费 BYOK 站
	// 提供"了解托管版"的入口，也不会让管理员在后台把它误改成任意跳转地址。
	HostedUpgradeURL string `json:"hostedUpgradeUrl,omitempty"`
}

func DefaultFeatureAvailability() FeatureAvailability {
	// 缺少配置代表尚未由运维接管；前台模型需要明确配置后才开放。
	return FeatureAvailability{
		ShortDramaEnabled:            true,
		TaskCenterEnabled:            true,
		CustomChannelsEnabled:        true,
		FrontendModelsEnabled:        false,
		PluginCenterEnabled:          true,
		SystemPluginsVisibleToUsers:  true,
		TimelineTranscriptionEnabled: true,
	}
}

func (s *Service) FeatureAvailability() (*PublicFeatureAvailability, error) {
	setting, value, err := s.readFeatureAvailability()
	if err != nil {
		return nil, err
	}
	return publicFeatureAvailability(setting, value), nil
}

func (s *Service) AdminFeatureAvailability(actor *model.User) (*PublicFeatureAvailability, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	return s.FeatureAvailability()
}

func (s *Service) UpdateFeatureAvailability(actor *model.User, value FeatureAvailability) (*PublicFeatureAvailability, error) {
	if err := s.requireAdmin(actor); err != nil {
		return nil, err
	}
	current, before, err := s.readFeatureAvailability()
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	setting := model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: string(encoded), UpdatedBy: actor.ID}
	if current != nil {
		setting.CreatedAt = current.CreatedAt
	}
	if err := s.repo.SaveSystemSetting(&setting); err != nil {
		return nil, err
	}
	if err := s.appendAdminAudit(actor, "feature_availability.update", "system_setting", featureAvailabilitySettingKey, "更新功能开放配置", map[string]any{"before": before, "after": value}); err != nil {
		return nil, err
	}
	return publicFeatureAvailability(&setting, value), nil
}

// EnsureFeatureAvailability 只在从未配置过功能开放时写入默认值。
//
// 托管实例首启需要一套「平台模式」默认值（例如关闭自建渠道），但运维一旦在后台
// 接管过功能开放，启动流程就不得再覆盖它：返回 false 表示已存在配置。
func (s *Service) EnsureFeatureAvailability(value FeatureAvailability) (bool, error) {
	setting, _, err := s.readFeatureAvailability()
	if err != nil {
		return false, err
	}
	if setting != nil {
		return false, nil
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	if err := s.repo.SaveSystemSetting(&model.SystemSetting{Key: featureAvailabilitySettingKey, ValueJSON: string(encoded), UpdatedBy: "hosted"}); err != nil {
		return false, err
	}
	return true, nil
}

// Enabled 按名称取一个开关，供"没有平台存储、只能用默认值"的装配复用。
func (v FeatureAvailability) Enabled(feature string) (bool, error) {
	switch feature {
	case FeatureShortDrama:
		return v.ShortDramaEnabled, nil
	case FeatureTaskCenter:
		return v.TaskCenterEnabled, nil
	case FeatureCustomChannels:
		return v.CustomChannelsEnabled, nil
	case FeatureFrontendModels:
		return v.FrontendModelsEnabled, nil
	case FeaturePluginCenter:
		return v.PluginCenterEnabled, nil
	case FeatureSystemPlugins:
		return v.SystemPluginsVisibleToUsers, nil
	case FeatureTimelineTranscription:
		return v.TimelineTranscriptionEnabled, nil
	default:
		return false, errors.New("未知功能开放配置")
	}
}

func (s *Service) FeatureEnabled(feature string) (bool, error) {
	_, value, err := s.readFeatureAvailability()
	if err != nil {
		return false, err
	}
	return value.Enabled(feature)
}

func (s *Service) RequireFeature(feature string) error {
	enabled, err := s.FeatureEnabled(feature)
	if err != nil {
		return err
	}
	if enabled {
		return nil
	}
	switch feature {
	case FeatureShortDrama:
		return kernel.Forbidden("短剧创作暂未开放")
	case FeatureTaskCenter:
		return kernel.Forbidden("任务中心暂未开放")
	case FeatureCustomChannels:
		return kernel.Forbidden("自定义渠道暂未开放")
	case FeatureFrontendModels:
		return kernel.Forbidden("前台模型目录暂未开放")
	case FeaturePluginCenter:
		return kernel.Forbidden("插件中心暂未开放")
	case FeatureSystemPlugins:
		return kernel.Forbidden("系统插件暂未向普通用户展示")
	case FeatureTimelineTranscription:
		return kernel.Forbidden("字幕转写暂未开放")
	default:
		return kernel.Forbidden("该功能暂未开放")
	}
}

func (s *Service) readFeatureAvailability() (*model.SystemSetting, FeatureAvailability, error) {
	setting, err := s.repo.SystemSetting(featureAvailabilitySettingKey)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, DefaultFeatureAvailability(), nil
	}
	if err != nil {
		return nil, FeatureAvailability{}, err
	}
	// 以全开放默认值为基底，避免已有三字段配置在升级后因缺少新字段而意外关闭功能。
	value := DefaultFeatureAvailability()
	if strings.TrimSpace(setting.ValueJSON) == "" || json.Unmarshal([]byte(setting.ValueJSON), &value) != nil {
		return nil, FeatureAvailability{}, errors.New("功能开放配置格式无效")
	}
	return setting, value, nil
}

func publicFeatureAvailability(setting *model.SystemSetting, value FeatureAvailability) *PublicFeatureAvailability {
	result := &PublicFeatureAvailability{
		FeatureAvailability: value,
		Configured:          setting != nil,
		HostedUpgradeURL:    strings.TrimSpace(os.Getenv("CANVAS_HOSTED_UPGRADE_URL")),
	}
	if setting != nil {
		result.UpdatedBy = setting.UpdatedBy
		result.UpdatedAt = setting.UpdatedAt
	}
	return result
}

// PublicFeatureAvailability projects the persisted feature flags without
// exposing the platform service internals to compatibility callers.
func ProjectFeatureAvailability(setting *model.SystemSetting, value FeatureAvailability) *PublicFeatureAvailability {
	return publicFeatureAvailability(setting, value)
}
