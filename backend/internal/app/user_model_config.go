package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"infinite-canvas/backend/internal/repository"
	"infinite-canvas/backend/internal/workspace"
)

// userModelConfigMaxBytes 与桌面版同一上限：模型配置是渠道/模型元数据，
// 不是素材，超过 2MB 基本可以判定为被误用成了文件上传接口。
const userModelConfigMaxBytes = 2 << 20

// UserModelConfigView 是账号私有模型配置的一次读取结果。
type UserModelConfigView struct {
	Config   map[string]any
	Revision int64
}

// LoadUserModelConfig 读取账号私有配置；从未保存过时返回 nil。
//
// 文档在库里是整段密文（enc:v1:...），这里解密后再交给调用方脱敏，
// 因此 Key 不会以明文形式出现在数据库备份或表结构导出里。
func (s *Service) LoadUserModelConfig(userID string) (*UserModelConfigView, error) {
	if s == nil || s.repo == nil {
		return nil, errors.New("当前实例未启用用户模型配置存储")
	}
	row, err := s.repo.UserModelConfig(userID)
	if err != nil || row == nil {
		return nil, err
	}
	plaintext, err := s.decryptSettingSecret(string(row.Document))
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err := json.Unmarshal([]byte(plaintext), &config); err != nil {
		return nil, errors.New("用户模型配置损坏，请重新填写渠道")
	}
	return &UserModelConfigView{Config: config, Revision: row.Revision}, nil
}

// SaveUserModelConfig 保存账号私有配置并返回新的 revision。
//
// 保存前先按 id 合并已保存的密钥：前端读到的是脱敏占位符，原样写回会把 Key
// 抹成 "__BEEFTV_REDACTED__"。合并规则复用桌面版那一份，避免两边各写一套。
func (s *Service) SaveUserModelConfig(userID string, config map[string]any, expectedRevision *int64) (int64, error) {
	if s == nil || s.repo == nil {
		return 0, errors.New("当前实例未启用用户模型配置存储")
	}
	if config == nil {
		return 0, errors.New("用户模型配置不能为空")
	}
	if err := validateUserModelConfig(config); err != nil {
		return 0, err
	}

	existing, err := s.LoadUserModelConfig(userID)
	if err != nil {
		return 0, err
	}
	if existing != nil {
		workspace.PreserveSecretsForStore(config, existing.Config)
	}
	encoded, err := json.Marshal(config)
	if err != nil {
		return 0, errors.New("用户模型配置格式错误")
	}
	if len(encoded) > userModelConfigMaxBytes {
		return 0, fmt.Errorf("%w：超过 2MB 上限", ErrUserModelConfigInvalid)
	}
	encrypted, err := s.encryptSettingSecret(string(encoded))
	if err != nil {
		return 0, err
	}
	revision, err := s.repo.SaveUserModelConfig(strings.TrimSpace(userID), []byte(encrypted), expectedRevision)
	if errors.Is(err, repository.ErrUserModelConfigRevisionConflict) {
		return revision, ErrModelConfigRevisionConflict
	}
	return revision, err
}

// validateUserModelConfig 卡住前端归一化会直接抛异常的形状。
//
// 这份文档现在是账号自己写的：字段类型错一次（例如把模型列表写成字符串），
// 前端每次水合都会在 normalizeChannels 里崩掉，这个账号的工作台就再也打不开了。
// 服务端只校验"会崩"的最小结构，新增字段仍可自由透传。
// ErrUserModelConfigInvalid 标记"用户写错了"，handler 据此回 400 而不是 500。
var ErrUserModelConfigInvalid = errors.New("用户模型配置格式错误")

func validateUserModelConfig(config map[string]any) error {
	rawChannels, present := config["channels"]
	if !present || rawChannels == nil {
		return nil
	}
	channels, ok := rawChannels.([]any)
	if !ok {
		return fmt.Errorf("%w：channels 必须是数组", ErrUserModelConfigInvalid)
	}
	for _, raw := range channels {
		channel, ok := raw.(map[string]any)
		if !ok {
			return fmt.Errorf("%w：渠道必须是对象", ErrUserModelConfigInvalid)
		}
		for _, key := range []string{"id", "name", "baseUrl", "apiKey", "secretKey", "apiFormat", "interfaceType"} {
			if value, exists := channel[key]; exists && value != nil {
				if _, ok := value.(string); !ok {
					return fmt.Errorf("%w：渠道 %s 必须是字符串", ErrUserModelConfigInvalid, key)
				}
			}
		}
		if value, exists := channel["models"]; exists && value != nil {
			models, ok := value.([]any)
			if !ok {
				return fmt.Errorf("%w：渠道 models 必须是数组", ErrUserModelConfigInvalid)
			}
			for _, model := range models {
				if _, ok := model.(string); !ok {
					return fmt.Errorf("%w：渠道 models 只能包含字符串", ErrUserModelConfigInvalid)
				}
			}
		}
		if value, exists := channel["headers"]; exists && value != nil {
			headers, ok := value.([]any)
			if !ok {
				return fmt.Errorf("%w：渠道 headers 必须是数组", ErrUserModelConfigInvalid)
			}
			for _, header := range headers {
				entry, ok := header.(map[string]any)
				if !ok {
					return fmt.Errorf("%w：headers 每条必须是对象", ErrUserModelConfigInvalid)
				}
				for _, key := range []string{"name", "value"} {
					if v, exists := entry[key]; exists && v != nil {
						if _, ok := v.(string); !ok {
							return fmt.Errorf("%w：headers 的 name/value 必须是字符串", ErrUserModelConfigInvalid)
						}
					}
				}
			}
		}
		if value, exists := channel["enabled"]; exists && value != nil {
			if _, ok := value.(bool); !ok {
				return fmt.Errorf("%w：渠道 enabled 必须是布尔值", ErrUserModelConfigInvalid)
			}
		}
	}
	return nil
}

// ErrModelConfigRevisionConflict 让 handler 层不必直接依赖 repository 的错误类型。
var ErrModelConfigRevisionConflict = errors.New("模型配置已被其他写入更新，请刷新后重试")
