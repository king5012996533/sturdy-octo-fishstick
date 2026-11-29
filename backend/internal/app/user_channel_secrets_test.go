package app

import (
	"encoding/json"
	"testing"

	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/workspace"
)

// enableCustomChannelsForTest 把功能开放切成 BYOK 形态，hydration 才会生效。
func enableCustomChannelsForTest(t *testing.T, svc *Service) {
	t.Helper()
	payload, err := json.Marshal(map[string]any{
		"shortDramaEnabled":           true,
		"taskCenterEnabled":           true,
		"customChannelsEnabled":       true,
		"frontendModelsEnabled":       false,
		"pluginCenterEnabled":         true,
		"systemPluginsVisibleToUsers": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: "feature_availability", ValueJSON: string(payload)}); err != nil {
		t.Fatal(err)
	}
}

func seedUserChannel(t *testing.T, svc *Service, userID string, channels ...map[string]any) {
	t.Helper()
	items := make([]any, 0, len(channels))
	for _, channel := range channels {
		items = append(items, channel)
	}
	if _, err := svc.SaveUserModelConfig(userID, map[string]any{"channels": items}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestHydrateUserChannelSecretsReplacesRedactedKey(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", map[string]any{
		"id": "mine", "baseUrl": "https://fal.run/", "apiKey": "sk-real", "models": []any{"fal-ai/flux/dev"},
	})
	input := map[string]any{"config": map[string]any{
		"baseUrl": "https://fal.run", "apiKey": workspace.RedactedSecret, "model": "fal-ai/flux/dev",
	}}
	if err := svc.hydrateUserChannelSecrets("user-1", input); err != nil {
		t.Fatal(err)
	}
	config := input["config"].(map[string]any)
	if config["apiKey"] != "sk-real" {
		t.Fatalf("应换回真实 Key，实际 %#v", config["apiKey"])
	}
}

// 浏览器自带真实 Key（本地直连/桌面）时不能被服务端覆盖。
func TestHydrateUserChannelSecretsKeepsClientKey(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", map[string]any{"id": "mine", "baseUrl": "https://fal.run", "apiKey": "sk-real"})
	input := map[string]any{"config": map[string]any{"baseUrl": "https://fal.run", "apiKey": "sk-from-client"}}
	if err := svc.hydrateUserChannelSecrets("user-1", input); err != nil {
		t.Fatal(err)
	}
	if input["config"].(map[string]any)["apiKey"] != "sk-from-client" {
		t.Fatal("不该覆盖客户端自带的 Key")
	}
}

// 同地址多个渠道且模型也无法消歧时必须报错：猜错就是把 A 的 Key 发给 B 的上游。
func TestHydrateUserChannelSecretsRejectsAmbiguousChannel(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1",
		map[string]any{"id": "a", "baseUrl": "https://relay.example.com", "apiKey": "sk-a"},
		map[string]any{"id": "b", "baseUrl": "https://relay.example.com", "apiKey": "sk-b"},
	)
	input := map[string]any{"config": map[string]any{"baseUrl": "https://relay.example.com", "apiKey": workspace.RedactedSecret}}
	if err := svc.hydrateUserChannelSecrets("user-1", input); err == nil {
		t.Fatal("无法消歧时应报错")
	}
}

func TestHydrateUserChannelSecretsSkipsWhenCustomChannelsDisabled(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	payload, err := json.Marshal(map[string]any{
		"shortDramaEnabled":           true,
		"taskCenterEnabled":           true,
		"customChannelsEnabled":       false,
		"frontendModelsEnabled":       false,
		"pluginCenterEnabled":         true,
		"systemPluginsVisibleToUsers": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.repo.SaveSystemSetting(&model.SystemSetting{Key: "feature_availability", ValueJSON: string(payload)}); err != nil {
		t.Fatal(err)
	}
	seedUserChannel(t, svc, "user-1", map[string]any{"id": "mine", "baseUrl": "https://fal.run", "apiKey": "sk-real"})
	input := map[string]any{"config": map[string]any{"baseUrl": "https://fal.run", "apiKey": workspace.RedactedSecret}}
	if err := svc.hydrateUserChannelSecrets("user-1", input); err != nil {
		t.Fatal(err)
	}
	if input["config"].(map[string]any)["apiKey"] != workspace.RedactedSecret {
		t.Fatal("功能关闭时不应解析自有渠道密钥")
	}
}

func TestResolveChannelModelCatalogSecretUsesStoredKey(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", map[string]any{"id": "mine", "baseUrl": "https://fal.run", "apiKey": "sk-real"})
	input := ChannelModelsRequest{BaseURL: "https://fal.run", APIKey: workspace.RedactedSecret}
	if err := svc.resolveChannelModelCatalogSecret("user-1", &input); err != nil {
		t.Fatal(err)
	}
	if input.APIKey != "sk-real" {
		t.Fatalf("拉取模型应使用服务端保存的 Key，实际 %#v", input.APIKey)
	}
}
