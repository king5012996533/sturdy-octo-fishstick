package app

import (
	"encoding/json"
	"strings"
	"testing"

	"gorm.io/gorm"
	"infinite-canvas/backend/internal/model"
)

func newHostedBYOKTestService(t *testing.T) (*Service, *gorm.DB) {
	t.Helper()
	svc, db, _, _ := creationTestService(t)
	svc.mode = serviceModeHosted
	if err := db.AutoMigrate(&model.UserModelConfig{}); err != nil {
		t.Fatal(err)
	}
	return svc, db
}

func imageChannel(id, baseURL, apiKey string, models ...string) map[string]any {
	profiles := make([]any, 0, len(models))
	items := make([]any, 0, len(models))
	for _, name := range models {
		items = append(items, name)
		profiles = append(profiles, map[string]any{"model": name, "capability": "image", "protocol": "openai-image"})
	}
	return map[string]any{
		"id": id, "name": "生图", "enabled": true, "baseUrl": baseURL,
		"apiKey": apiKey, "apiFormat": "openai", "models": items, "modelProfiles": profiles,
	}
}

// BYOK 模式的模型目录必须来自账号自己的渠道，并且不能把 Key 或上游地址
// 回传给 Agent。
func TestHostedBYOKModelListUsesAccountChannelWithoutSecrets(t *testing.T) {
	svc, _ := newHostedBYOKTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", imageChannel("img", "https://img.example.com/v1", "sk-user-image", "gpt-image-2"))

	catalog, err := svc.cloudAgentModelList("user-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(catalog)
	if !strings.Contains(string(encoded), `"byokModelKey":"gpt-image-2"`) {
		t.Fatalf("目录应包含自带渠道模型: %s", encoded)
	}
	if strings.Contains(string(encoded), "sk-user-image") || strings.Contains(string(encoded), "img.example.com") {
		t.Fatalf("目录不能泄漏账号密钥或上游地址: %s", encoded)
	}

	item, ok := svc.agentChannelModel("user-1", "gpt-image-2")
	if !ok || item.APIKey != "sk-user-image" || item.BaseURL != "https://img.example.com/v1" {
		t.Fatalf("服务端应能解析账号渠道，实际 %#v", item)
	}
}

// 解析出的任务配置必须是"自定义渠道"：没有 channelId，带 baseUrl/apiKey。
// 这是平台跳过积分扣费、直接用用户 Key 出网的唯一判据。
func TestHostedBYOKMediaConfigIsCustomChannel(t *testing.T) {
	svc, _ := newHostedBYOKTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", imageChannel("img", "https://img.example.com/v1", "sk-user-image", "gpt-image-2"))

	item, ok := svc.agentChannelModel("user-1", "gpt-image-2")
	if !ok {
		t.Fatal("未解析到账号模型")
	}
	config := map[string]any{"count": "1"}
	applyBYOKMediaConfig(config, item)
	if _, exists := config["channelId"]; exists {
		t.Fatalf("自带渠道不能写 channelId，否则会走平台计费: %#v", config)
	}
	if config["baseUrl"] != "https://img.example.com/v1" || config["apiKey"] != "sk-user-image" || config["model"] != "gpt-image-2" {
		t.Fatalf("任务配置错误: %#v", config)
	}
	if !taskInputUsesCustomChannel(map[string]any{"config": config}) {
		t.Fatal("自带渠道任务必须被识别为不计费")
	}
}

// 账号保存过渠道后就不再回落到平台渠道，即使平台有同名模型。
func TestHostedBYOKDoesNotFallBackToPlatformWhenAccountHasConfig(t *testing.T) {
	svc, _ := newHostedBYOKTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedPlatformChannel(t, svc, imageChannel("platform-img", "https://platform.example.com/v1", "sk-platform-image", "gpt-image-2"))
	seedUserChannel(t, svc, "user-1", imageChannel("img", "https://img.example.com/v1", "sk-user-image", "another-image"))

	if item, ok := svc.agentChannelModel("user-1", "gpt-image-2"); ok {
		t.Fatalf("账号有自己的配置时不能落到平台渠道: %#v", item)
	}
	item, ok := svc.agentChannelModel("user-1", "another-image")
	if !ok || item.APIKey != "sk-user-image" {
		t.Fatalf("应使用账号自己的 Key: %#v", item)
	}
}

// 从未保存过渠道的账号（管理员首次启动）回落到平台快照，与文本 Agent 一致。
func TestHostedBYOKFallsBackToPlatformChannelForUnconfiguredAccount(t *testing.T) {
	svc, _ := newHostedBYOKTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedPlatformChannel(t, svc, imageChannel("platform-img", "https://platform.example.com/v1", "sk-platform-image", "gpt-image-2"))

	item, ok := svc.agentChannelModel("admin-user", "gpt-image-2")
	if !ok || item.APIKey != "sk-platform-image" {
		t.Fatalf("未配置账号应回落到平台渠道，实际 %#v", item)
	}
}

// 目录要带与提交校验一致的默认能力规格，Agent 才知道可选画幅。
func TestHostedBYOKModelListIncludesDefaultOptions(t *testing.T) {
	svc, _ := newHostedBYOKTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", imageChannel("img", "https://img.example.com/v1", "sk-user-image", "gpt-image-2"))

	catalog, err := svc.cloudAgentModelList("user-1", nil)
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := catalog.(map[string]any)
	for _, item := range coerceCatalogModels(payload["models"]) {
		selection, _ := item["selection"].(map[string]any)
		if stringValue(selection["byokModelKey"]) == "gpt-image-2" {
			if item["options"] == nil {
				t.Fatal("自带渠道模型缺少默认能力规格")
			}
			return
		}
	}
	t.Fatal("目录未包含自带渠道模型")
}
