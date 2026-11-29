package app

import (
	"encoding/json"
	"testing"
)

// 托管模式下 Agent 在服务端持久执行，拿不到浏览器里的渠道密钥。这里必须能
// 从账号级加密配置里解出模型路由，否则只传 model 的请求会被准入直接拒绝。
func TestHostedAgentUsesAccountModelConfig(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", map[string]any{
		"id":      "text-channel",
		"name":    "文本模型",
		"enabled": true,
		"baseUrl": "https://llm.example.com/v1",
		"apiKey":  "sk-account-secret",
		"models":  []any{"deepseek-flash"},
		"modelProfiles": []any{
			map[string]any{"model": "deepseek-flash", "capability": "text", "protocol": "chat-completion"},
		},
	})

	config, ok := svc.managedAgentProviderConfig("user-1", "deepseek-flash")
	if !ok {
		t.Fatal("托管模式应能解析账号级模型配置")
	}
	if config["baseUrl"] != "https://llm.example.com/v1" || config["apiKey"] != "sk-account-secret" {
		t.Fatalf("应注入账号级渠道与解密后的 Key，实际 %#v", config)
	}
	if config["interfaceType"] != "chat-completion" {
		t.Fatalf("应使用模型档案里的协议，实际 %#v", config["interfaceType"])
	}

	req := CloudAgentRequest{
		ConversationID: "agent-hosted-text",
		Prompt:         "分析这段剧情",
		Model:          "deepseek-flash",
		PermissionMode: "read_only",
		IdempotencyKey: "agent-hosted-text-key",
	}
	if err := svc.validateCloudAgentRequestForService("user-1", &req); err != nil {
		t.Fatalf("只传模型的托管 Agent 请求应被接受: %v", err)
	}
	if req.ChannelID != localAgentManagedChannelID || req.ChannelModelKey != "deepseek-flash" {
		t.Fatalf("应落到受管本地渠道，实际 channel=%q key=%q", req.ChannelID, req.ChannelModelKey)
	}

	// 模型是账号私有资产：另一个账号不能借同一份配置起跑。
	other := CloudAgentRequest{
		ConversationID: "agent-hosted-text",
		Prompt:         "分析这段剧情",
		Model:          "deepseek-flash",
		PermissionMode: "read_only",
		IdempotencyKey: "agent-hosted-text-key",
	}
	if err := svc.validateCloudAgentRequestForService("user-2", &other); err == nil {
		t.Fatal("其他账号不应复用 user-1 的模型配置")
	}
}

func TestHostedAgentIgnoresDisabledChannel(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedUserChannel(t, svc, "user-1", map[string]any{
		"id":      "disabled-text",
		"name":    "停用渠道",
		"enabled": false,
		"baseUrl": "https://llm.example.com/v1",
		"apiKey":  "sk-account-secret",
		"models":  []any{"deepseek-flash"},
	})
	if _, ok := svc.managedAgentProviderConfig("user-1", "deepseek-flash"); ok {
		t.Fatal("停用渠道不应被解析成可用模型")
	}
}

func seedPlatformChannel(t *testing.T, svc *Service, channel map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"channels": []any{channel}})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveLocalModelConfig(body); err != nil {
		t.Fatal(err)
	}
}

// 管理员和从未配置过自有渠道的账号走平台渠道（builtin+local）。线上 BYOK
// 实例的文本/生图 Key 就存在这份服务端快照里，Agent 必须能解析到它。
func TestHostedAgentFallsBackToPlatformConfig(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedPlatformChannel(t, svc, map[string]any{
		"id":      "platform-text",
		"name":    "平台文本模型",
		"enabled": true,
		"baseUrl": "https://api.deepseek.com",
		"apiKey":  "sk-platform-secret",
		"models":  []any{"deepseek-flash"},
		"modelProfiles": []any{
			map[string]any{"model": "deepseek-flash", "capability": "text", "protocol": "chat-completion"},
		},
	})

	config, ok := svc.managedAgentProviderConfig("admin-user", "deepseek-flash")
	if !ok {
		t.Fatal("账号没有自有配置时应回退到平台渠道")
	}
	if config["baseUrl"] != "https://api.deepseek.com" || config["apiKey"] != "sk-platform-secret" {
		t.Fatalf("应注入平台渠道配置，实际 %#v", config)
	}

	req := CloudAgentRequest{
		ConversationID: "agent-platform-text",
		Prompt:         "分析这段剧情",
		Model:          "deepseek-flash",
		PermissionMode: "read_only",
		IdempotencyKey: "agent-platform-text-key",
	}
	if err := svc.validateCloudAgentRequestForService("admin-user", &req); err != nil {
		t.Fatalf("管理员只传模型的请求应被接受: %v", err)
	}
	if req.ChannelID != localAgentManagedChannelID {
		t.Fatalf("应落到受管本地渠道，实际 %q", req.ChannelID)
	}
}

// 账号已有自有配置时不允许回退：模型名相同但上游不同，静默换渠道会
// 把请求和密钥都发到用户没选的地址。
func TestHostedAgentDoesNotFallBackWhenUserConfigExists(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	enableCustomChannelsForTest(t, svc)
	seedPlatformChannel(t, svc, map[string]any{
		"id":      "platform-text",
		"name":    "平台文本模型",
		"enabled": true,
		"baseUrl": "https://api.deepseek.com",
		"apiKey":  "sk-platform-secret",
		"models":  []any{"deepseek-flash"},
	})
	seedUserChannel(t, svc, "user-1", map[string]any{
		"id":      "user-image",
		"name":    "自建生图",
		"enabled": true,
		"baseUrl": "https://image.example.com/v1",
		"apiKey":  "sk-user-secret",
		"models":  []any{"gpt-image-2"},
	})

	if _, ok := svc.managedAgentProviderConfig("user-1", "deepseek-flash"); ok {
		t.Fatal("账号已有自有配置时不应回退到平台渠道")
	}
}
