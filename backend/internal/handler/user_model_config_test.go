package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"infinite-canvas/backend/internal/app"
	"infinite-canvas/backend/internal/model"
	"infinite-canvas/backend/internal/repository"
	"infinite-canvas/backend/internal/workspace"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

type byokModelConfigFixture struct {
	router *gin.Engine
	svc    *app.Service
}

// newBYOKModelConfigFixture 建一个托管实例：开放自建渠道时普通账号读写自己的配置，
// 关闭时仍然只读平台目录。会话与工作区作用域按宿主中间件的顺序注入。
func newBYOKModelConfigFixture(t *testing.T, userID string, customChannelsEnabled bool) byokModelConfigFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.UserModelConfig{}, &model.SystemSetting{}); err != nil {
		t.Fatal(err)
	}
	features, err := json.Marshal(map[string]any{
		"shortDramaEnabled":           true,
		"taskCenterEnabled":           true,
		"customChannelsEnabled":       customChannelsEnabled,
		"frontendModelsEnabled":       false,
		"pluginCenterEnabled":         true,
		"systemPluginsVisibleToUsers": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.SystemSetting{Key: "feature_availability", ValueJSON: string(features)}).Error; err != nil {
		t.Fatal(err)
	}
	svc := app.New(repository.New(db), dir)
	store, err := workspace.NewProviderConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		SetSessionUser(c, model.User{ID: userID, DisplayName: "tester", Role: model.UserRoleUser, Status: model.UserStatusActive})
		c.Next()
	})
	router.Use(WorkspaceMiddleware(workspace.Context{ID: userID, DataDir: dir}))
	router.Use(RuntimeDependenciesMiddleware(RuntimeDependencies{ProviderConfig: store}))
	RegisterWorkspaceRoutes(router.Group("/api"), svc)
	return byokModelConfigFixture{router: router, svc: svc}
}

func doModelConfigRequest(t *testing.T, router *gin.Engine, method, body string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(method, "/api/workspace/model-config", strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	var envelope struct {
		Code int            `json:"code"`
		Msg  string         `json:"msg"`
		Data map[string]any `json:"data"`
	}
	if response.Body.Len() > 0 {
		if err := json.Unmarshal(response.Body.Bytes(), &envelope); err != nil {
			t.Fatalf("响应不是 JSON 信封：%s", response.Body.String())
		}
	}
	return response, map[string]any{"code": envelope.Code, "msg": envelope.Msg, "data": envelope.Data}
}

func TestBYOKModelConfigPersistsPerAccount(t *testing.T) {
	fixture := newBYOKModelConfigFixture(t, "user-a", true)

	response, _ := doModelConfigRequest(t, fixture.router, http.MethodGet, "")
	if response.Code != http.StatusOK {
		t.Fatalf("首次读取状态码 = %d，响应 %s", response.Code, response.Body.String())
	}

	body := `{"config":{"channels":[{"id":"mine","name":"我的渠道","baseUrl":"https://api.example.com/v1","apiKey":"sk-user-a","models":["m1"]}]},"expectedRevision":0}`
	response, _ = doModelConfigRequest(t, fixture.router, http.MethodPut, body)
	if response.Code != http.StatusOK {
		t.Fatalf("保存状态码 = %d，响应 %s", response.Code, response.Body.String())
	}

	response, parsed := doModelConfigRequest(t, fixture.router, http.MethodGet, "")
	if response.Code != http.StatusOK {
		t.Fatalf("再次读取状态码 = %d", response.Code)
	}
	config, _ := parsed["data"].(map[string]any)["config"].(map[string]any)
	channels, _ := config["channels"].([]any)
	if len(channels) != 1 {
		t.Fatalf("应读回一个渠道，实际 %#v", config)
	}
	channel := channels[0].(map[string]any)
	if channel["apiKey"] != workspace.RedactedSecret {
		t.Fatalf("响应应返回脱敏占位符，实际 %#v", channel["apiKey"])
	}
	view, err := fixture.svc.LoadUserModelConfig("user-a")
	if err != nil || view == nil {
		t.Fatalf("服务层读取失败: %#v, %v", view, err)
	}
	stored := view.Config["channels"].([]any)[0].(map[string]any)
	if stored["apiKey"] != "sk-user-a" {
		t.Fatalf("落库应保留真实 Key，实际 %#v", stored["apiKey"])
	}
}

// 配置文档现在由账号自己写：类型写错时必须当场拒绝。放进去以后前端每次水合都会
// 在归一化阶段抛异常，这个账号的工作台就打不开了。
func TestBYOKModelConfigRejectsMalformedChannels(t *testing.T) {
	fixture := newBYOKModelConfigFixture(t, "user-a", true)
	cases := []string{
		`{"config":{"channels":"nope"}}`,
		`{"config":{"channels":[{"id":"ch1","models":"not-an-array"}]}}`,
		`{"config":{"channels":[{"id":"ch1","models":[{"id":"m1"}]}]}}`,
		`{"config":{"channels":[{"id":"ch1","enabled":"yes"}]}}`,
		`{"config":{"channels":[{"id":"ch1","headers":[{"name":1}]}]}}`,
	}
	for _, body := range cases {
		response, parsed := doModelConfigRequest(t, fixture.router, http.MethodPut, body)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("脏配置应回 400，body=%s 状态码=%d 响应=%s", body, response.Code, response.Body.String())
		}
		if parsed["code"] == nil {
			t.Fatalf("错误响应应带业务码：%s", response.Body.String())
		}
	}
	if view, _ := fixture.svc.LoadUserModelConfig("user-a"); view != nil {
		t.Fatalf("脏配置不应落库，实际 %#v", view)
	}
}

func TestBYOKModelConfigIsolatedBetweenAccounts(t *testing.T) {
	first := newBYOKModelConfigFixture(t, "user-a", true)
	body := `{"config":{"channels":[{"id":"mine","apiKey":"sk-user-a"}]}}`
	if response, _ := doModelConfigRequest(t, first.router, http.MethodPut, body); response.Code != http.StatusOK {
		t.Fatalf("保存失败: %s", response.Body.String())
	}

	// 同一份数据库、另一个账号：不能读到别人的渠道，也不能写坏别人的配置。
	second := newBYOKModelConfigFixtureOnService(t, first.svc, "user-b")
	response, parsed := doModelConfigRequest(t, second.router, http.MethodGet, "")
	if response.Code != http.StatusOK {
		t.Fatalf("读取状态码 = %d", response.Code)
	}
	if parsed["data"].(map[string]any)["config"] != nil {
		t.Fatalf("新账号不应看到别人的配置，实际 %#v", parsed["data"])
	}
	if view, _ := first.svc.LoadUserModelConfig("user-a"); view == nil || view.Config["channels"] == nil {
		t.Fatal("另一个账号的读取不应影响原账号的配置")
	}
}

// newBYOKModelConfigFixtureOnService 复用同一个服务与数据库，只换会话身份。
func newBYOKModelConfigFixtureOnService(t *testing.T, svc *app.Service, userID string) byokModelConfigFixture {
	t.Helper()
	gin.SetMode(gin.TestMode)
	dir := t.TempDir()
	store, err := workspace.NewProviderConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	router := gin.New()
	router.Use(func(c *gin.Context) {
		SetSessionUser(c, model.User{ID: userID, DisplayName: "tester", Role: model.UserRoleUser, Status: model.UserStatusActive})
		c.Next()
	})
	router.Use(WorkspaceMiddleware(workspace.Context{ID: userID, DataDir: dir}))
	router.Use(RuntimeDependenciesMiddleware(RuntimeDependencies{ProviderConfig: store}))
	RegisterWorkspaceRoutes(router.Group("/api"), svc)
	return byokModelConfigFixture{router: router, svc: svc}
}

func TestHostedModelConfigWriteRejectedWhenCustomChannelsDisabled(t *testing.T) {
	fixture := newBYOKModelConfigFixture(t, "user-a", false)
	body := `{"config":{"channels":[{"id":"mine","apiKey":"sk-user-a"}]}}`
	response, _ := doModelConfigRequest(t, fixture.router, http.MethodPut, body)
	if response.Code != http.StatusForbidden {
		t.Fatalf("关闭自建渠道时写入应 403，实际 %d，响应 %s", response.Code, response.Body.String())
	}
}
