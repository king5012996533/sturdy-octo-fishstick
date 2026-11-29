package app

import (
	"testing"

	"infinite-canvas/backend/internal/model"
)

func customChannelTaskInput(baseURL string, apiKey string) map[string]any {
	return map[string]any{
		"mode": "image",
		"config": map[string]any{
			"baseUrl": baseURL,
			"apiKey":  apiKey,
			"model":   "my-image-model",
		},
		"capabilityOptions": map[string]any{"count": 1},
	}
}

func TestChargeTaskCreditsSkipsUserSuppliedChannel(t *testing.T) {
	svc, ledger := newTaskCreditTestService(t)
	task := &model.Task{ID: "task-byok", UserID: "user-1", Type: "canvas_image", Operation: "text_to_image"}

	if err := svc.chargeTaskCredits(task, customChannelTaskInput("https://api.example.com/v1", "sk-user")); err != nil {
		t.Fatalf("自带渠道不应因计费失败: %v", err)
	}
	if len(ledger.requests) != 0 {
		t.Fatalf("自带渠道不应调用计费端口，实际 %#v", ledger.requests)
	}

	quote, err := svc.quoteTaskCredits(task, customChannelTaskInput("https://api.example.com/v1", "sk-user"))
	if err != nil {
		t.Fatalf("自带渠道试算失败: %v", err)
	}
	if quote == nil || !quote.Priced || quote.Credits != 0 {
		t.Fatalf("自带渠道应报 0 积分且已定价，实际 %#v", quote)
	}
	if len(ledger.requests) != 0 {
		t.Fatalf("自带渠道试算也不应调用计费端口，实际 %#v", ledger.requests)
	}
}

// TestChargeTaskCreditsStillBillsWhenSystemChannelPresent 守住绕过计费的入口：
// 只要请求里带了系统渠道 ID，即使同时塞了 baseUrl/apiKey 也按系统渠道计费。
func TestChargeTaskCreditsStillBillsWhenSystemChannelPresent(t *testing.T) {
	svc, ledger := newTaskCreditTestService(t)
	task := &model.Task{ID: "task-sys", UserID: "user-1", Type: "canvas_video", Operation: "image_to_video"}
	input := map[string]any{
		"mode": "video",
		"config": map[string]any{
			"channelId":       "CHANNEL_000007",
			"channelModelKey": "seedance-2.5",
			"baseUrl":         "https://api.example.com/v1",
			"apiKey":          "sk-user",
			"model":           "seedance-2.5",
			"videoSeconds":    "10",
		},
		"capabilityOptions": map[string]any{"videoSeconds": "10"},
	}

	if err := svc.chargeTaskCredits(task, input); err != nil {
		t.Fatalf("系统渠道预扣失败: %v", err)
	}
	if len(ledger.requests) != 1 {
		t.Fatalf("系统渠道必须计费，实际调用 %d 次", len(ledger.requests))
	}
	if ledger.requests[0].ModelKey != "CHANNEL_000007::seedance-2.5" {
		t.Fatalf("计费模型标识应为系统渠道，实际 %q", ledger.requests[0].ModelKey)
	}
}

// TestChargeTaskCreditsStillBillsWhenBaseURLIsPlatformRelay 覆盖把 Base URL 指向
// 平台转发地址的请求：它会被识别成系统渠道，不能当成自带渠道白嫖。
func TestChargeTaskCreditsStillBillsWhenBaseURLIsPlatformRelay(t *testing.T) {
	svc, ledger := newTaskCreditTestService(t)
	task := &model.Task{ID: "task-relay", UserID: "user-1", Type: "canvas_image", Operation: "text_to_image"}
	input := customChannelTaskInput("/api/ai/system/CHANNEL_000009", "sk-user")
	input["config"].(map[string]any)["channelId"] = ""
	input["config"].(map[string]any)["channelModelKey"] = "gpt-image-2"
	input["config"].(map[string]any)["model"] = "gpt-image-2"

	if err := svc.chargeTaskCredits(task, input); err != nil {
		t.Fatalf("预扣失败: %v", err)
	}
	if len(ledger.requests) != 1 {
		t.Fatalf("平台转发地址必须计费，实际调用 %d 次", len(ledger.requests))
	}
}
