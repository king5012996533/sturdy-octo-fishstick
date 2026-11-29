package providerpreset

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
)

//go:embed catalog/*.json
var catalogFiles embed.FS

type ModelProfile struct {
	Model            string          `json:"model"`
	Capability       string          `json:"capability"`
	Protocol         string          `json:"protocol"`
	CapabilityConfig json.RawMessage `json:"capabilityConfig"`
}

type ChannelPreset struct {
	ID              string         `json:"id"`
	DisplayName     string         `json:"displayName"`
	BaseURL         string         `json:"baseUrl"`
	CatalogProtocol string         `json:"catalogProtocol"`
	PresetVersion   int            `json:"presetVersion"`
	Pinned          bool           `json:"pinned"`
	Models          []ModelProfile `json:"models"`
	Metadata        map[string]any `json:"metadata,omitempty"`
}

var builtins = mustLoadCatalog()

// BuiltinChannelsEnabled 决定是否向工作区注入内置渠道预设。
//
// BYOK 部署（用户自备 API Key）通过 CANVAS_DISABLE_BUILTIN_CHANNELS 关闭注入，
// 模型配置页就只呈现用户自己添加的渠道；商业站不设置该变量，行为保持不变。
func BuiltinChannelsEnabled() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CANVAS_DISABLE_BUILTIN_CHANNELS"))) {
	case "1", "true", "yes", "on":
		return false
	}
	return true
}

func BuiltinChannels() []ChannelPreset {
	if !BuiltinChannelsEnabled() {
		return nil
	}
	result := make([]ChannelPreset, len(builtins))
	for index := range builtins {
		result[index] = builtins[index].Clone()
	}
	return result
}

func BeefAPI() ChannelPreset {
	for _, preset := range builtins {
		if preset.ID == "beefapi" {
			return preset.Clone()
		}
	}
	panic("BeefAPI preset missing")
}

func (preset ChannelPreset) Model(name string) (ModelProfile, bool) {
	for _, profile := range preset.Models {
		if profile.Model == name {
			return profile, true
		}
	}
	return ModelProfile{}, false
}

func (preset ChannelPreset) Clone() ChannelPreset {
	body, err := json.Marshal(preset)
	if err != nil {
		panic(err)
	}
	var clone ChannelPreset
	if err := json.Unmarshal(body, &clone); err != nil {
		panic(err)
	}
	return clone
}

func Validate(preset ChannelPreset) error {
	if strings.TrimSpace(preset.ID) == "" || strings.TrimSpace(preset.DisplayName) == "" || strings.TrimSpace(preset.BaseURL) == "" {
		return errors.New("provider preset identity is incomplete")
	}
	if preset.PresetVersion < 1 {
		return errors.New("provider preset must be versioned")
	}
	if containsSecretField(preset.Metadata) {
		return errors.New("provider preset must not contain secrets")
	}
	seen := make(map[string]struct{}, len(preset.Models))
	for _, profile := range preset.Models {
		if strings.TrimSpace(profile.Model) == "" || strings.TrimSpace(profile.Capability) == "" {
			return errors.New("provider model identity is incomplete")
		}
		if _, ok := seen[profile.Model]; ok {
			return fmt.Errorf("duplicate provider model %q", profile.Model)
		}
		seen[profile.Model] = struct{}{}
		if !knownProtocol(profile.Protocol) {
			return fmt.Errorf("unknown provider protocol %q", profile.Protocol)
		}
		if len(profile.CapabilityConfig) == 0 || !json.Valid(profile.CapabilityConfig) {
			return fmt.Errorf("invalid capability config for %q", profile.Model)
		}
	}
	return nil
}

func mustLoadCatalog() []ChannelPreset {
	presets, err := loadCatalog(catalogFiles, "catalog")
	if err != nil {
		panic(err)
	}
	return presets
}

func loadCatalog(files fs.FS, dir string) ([]ChannelPreset, error) {
	entries, err := fs.ReadDir(files, dir)
	if err != nil {
		return nil, err
	}
	presets := make([]ChannelPreset, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		// 打包/传输过程中混入的 AppleDouble 旁注文件（._name）不是预设，
		// 一旦被当成 JSON 解码就会让服务在启动前 panic。
		if strings.HasPrefix(entry.Name(), "._") || strings.HasPrefix(entry.Name(), ".") || strings.HasPrefix(entry.Name(), "_") {
			continue
		}
		body, err := fs.ReadFile(files, dir+"/"+entry.Name())
		if err != nil {
			return nil, err
		}
		decoder := json.NewDecoder(bytes.NewReader(body))
		decoder.DisallowUnknownFields()
		var preset ChannelPreset
		if err := decoder.Decode(&preset); err != nil {
			return nil, fmt.Errorf("decode provider preset %s: %w", entry.Name(), err)
		}
		if err := Validate(preset); err != nil {
			return nil, fmt.Errorf("validate provider preset %s: %w", entry.Name(), err)
		}
		presets = append(presets, preset)
	}
	return presets, nil
}

func knownProtocol(value string) bool {
	switch value {
	case "chat-completion", "openai-response", "claude-api", "openai-image", "openai-audio", "async-audio", "newapi", "newapi-channel-1", "newapi-channel-2", "xai-video":
		return true
	default:
		return false
	}
}

func containsSecretField(value any) bool {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			normalized := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), "_", ""))
			if normalized == "apikey" || normalized == "token" || normalized == "secret" || strings.HasSuffix(normalized, "token") || strings.HasSuffix(normalized, "secret") {
				return true
			}
			if containsSecretField(child) {
				return true
			}
		}
	case []any:
		for _, child := range typed {
			if containsSecretField(child) {
				return true
			}
		}
	}
	return false
}
