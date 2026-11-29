package app

import (
	"strings"
	"testing"

	"infinite-canvas/backend/internal/model"
)

func newUserModelConfigTestService(t *testing.T) (*Service, string) {
	t.Helper()
	svc, db := newFeatureAvailabilityTestService(t)
	if err := db.AutoMigrate(&model.UserModelConfig{}); err != nil {
		t.Fatal(err)
	}
	return svc, svc.dataDir
}

func TestSaveUserModelConfigEncryptsAtRest(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	config := map[string]any{
		"channels": []any{map[string]any{"id": "mine", "apiKey": "sk-user-secret"}},
	}
	if _, err := svc.SaveUserModelConfig("user-1", config, nil); err != nil {
		t.Fatal(err)
	}
	row, err := svc.repo.UserModelConfig("user-1")
	if err != nil || row == nil {
		t.Fatalf("读取行失败: %#v, %v", row, err)
	}
	if !strings.HasPrefix(string(row.Document), "enc:v1:") {
		t.Fatalf("落库内容应加密，实际 %q", string(row.Document))
	}
	if strings.Contains(string(row.Document), "sk-user-secret") {
		t.Fatal("落库内容不应包含明文 Key")
	}
	view, err := svc.LoadUserModelConfig("user-1")
	if err != nil || view == nil {
		t.Fatalf("读取失败: %#v, %v", view, err)
	}
	channels := view.Config["channels"].([]any)
	channel := channels[0].(map[string]any)
	if channel["apiKey"] != "sk-user-secret" {
		t.Fatalf("解密后应拿到原 Key，实际 %#v", channel["apiKey"])
	}
}

func TestSaveUserModelConfigKeepsRedactedSecrets(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	original := map[string]any{
		"channels": []any{map[string]any{"id": "mine", "name": "我的渠道", "apiKey": "sk-user-secret"}},
	}
	if _, err := svc.SaveUserModelConfig("user-1", original, nil); err != nil {
		t.Fatal(err)
	}

	// 前端读到的是占位符，再原样提交回来：保存时必须换回真实 Key。
	incoming := map[string]any{
		"channels": []any{map[string]any{"id": "mine", "name": "改名后的渠道", "apiKey": "__BEEFTV_REDACTED__"}},
	}
	if _, err := svc.SaveUserModelConfig("user-1", incoming, nil); err != nil {
		t.Fatal(err)
	}
	view, err := svc.LoadUserModelConfig("user-1")
	if err != nil || view == nil {
		t.Fatalf("读取失败: %#v, %v", view, err)
	}
	channel := view.Config["channels"].([]any)[0].(map[string]any)
	if channel["apiKey"] != "sk-user-secret" {
		t.Fatalf("Key 应被保留，实际 %#v", channel["apiKey"])
	}
	if channel["name"] != "改名后的渠道" {
		t.Fatalf("其他字段应更新，实际 %#v", channel["name"])
	}
}

func TestLoadUserModelConfigMissingReturnsNil(t *testing.T) {
	svc, _ := newUserModelConfigTestService(t)
	view, err := svc.LoadUserModelConfig("nobody")
	if err != nil || view != nil {
		t.Fatalf("未保存过应返回 nil，实际 %#v, %v", view, err)
	}
}
