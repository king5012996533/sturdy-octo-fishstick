package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"infinite-canvas/backend/internal/app"
	"infinite-canvas/backend/internal/beefapi"
	"infinite-canvas/backend/internal/workspace"

	"github.com/gin-gonic/gin"
)

// RegisterWorkspaceRoutes exposes the desktop-first bootstrap contract. The
// workspace scope is injected by the runtime before the router is mounted, so
// this endpoint never reads a cookie or creates an AuthSession.
func RegisterWorkspaceRoutes(r *gin.RouterGroup, svc *app.Service) {
	r.GET("/workspace/bootstrap", func(c *gin.Context) {
		scope, err := CurrentWorkspace(c)
		if err != nil {
			fail(c, http.StatusInternalServerError, err)
			return
		}
		user, err := currentUser(c, svc)
		if err != nil {
			failService(c, err)
			return
		}
		publicUser := app.AuthUser{User: *user}
		// Desktop model configuration is persisted separately under the workspace
		// data directory. The bootstrap contract contains no account metadata.
		logicalModels := []app.PublicLogicalModel{}
		limits, err := svc.PublicRuntimeLimits()
		if err != nil {
			failService(c, err)
			return
		}
		features, err := svc.FeatureAvailability()
		if err != nil {
			failService(c, err)
			return
		}
		contract := LocalDesktopContract()
		ok(c, gin.H{
			"contractVersion": contract.Version,
			"profile":         contract.Profile,
			"capabilities":    contract.Capabilities,
			"workspace": gin.H{
				"id":      scope.ID,
				"name":    "本地工作区",
				"owner":   "local",
				"storage": "sqlite",
			},
			"user":          publicUser,
			"storageMode":   "local",
			"logicalModels": logicalModels,
			"runtimeLimits": limits,
			"features":      features,
		})
	})
	r.GET("/workspace/model-config", func(c *gin.Context) {
		access, accessErr := modelConfigAccessFor(c, svc)
		if accessErr != nil {
			failService(c, accessErr)
			return
		}
		if _, err := workspaceForLocalRequest(c, svc); err != nil {
			fail(c, http.StatusUnauthorized, err)
			return
		}
		if access == modelConfigAccessUser {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			view, err := svc.LoadUserModelConfig(user.ID)
			if err != nil {
				failService(c, err)
				return
			}
			if view == nil {
				ok(c, gin.H{"config": nil, "revision": 0, "source": "user"})
				return
			}
			ok(c, gin.H{"config": redactUserModelConfig(view.Config), "revision": view.Revision, "source": "user", "health": "ready"})
			return
		}
		providerConfig := requestProviderConfig(c, svc)
		if versioned, supportsVersioning := providerConfig.(VersionedProviderConfig); supportsVersioning {
			effective, health, err := versioned.LoadEffectiveModelConfig()
			if err != nil {
				failService(c, err)
				return
			}
			config := redactModelConfig(c, svc, effective.Config)
			source := "builtin+local"
			if access == modelConfigAccessCatalog {
				config = platformModelCatalogView(config)
				source = "platform-catalog"
			}
			ok(c, gin.H{"config": config, "revision": effective.Revision, "health": health, "source": source})
			return
		}
		body, err := providerConfig.ReadLocalModelConfig()
		if err != nil {
			failService(c, err)
			return
		}
		if len(body) == 0 {
			ok(c, gin.H{"config": nil})
			return
		}
		var config map[string]any
		if err := json.Unmarshal(body, &config); err != nil {
			fail(c, http.StatusInternalServerError, errors.New("本地模型配置损坏"))
			return
		}
		config = redactModelConfig(c, svc, config)
		if access == modelConfigAccessCatalog {
			ok(c, gin.H{"config": platformModelCatalogView(config), "source": "platform-catalog"})
			return
		}
		ok(c, gin.H{"config": config})
	})
	r.PUT("/workspace/model-config", func(c *gin.Context) {
		access, accessErr := modelConfigAccessFor(c, svc)
		if accessErr != nil {
			failService(c, accessErr)
			return
		}
		if access == modelConfigAccessCatalog {
			// 平台配置在进程里只有一份，普通账号写进来会改掉所有账号的模型路由。
			failService(c, app.Forbidden("平台模型配置由管理员维护，当前账号没有修改权限"))
			return
		}
		if _, err := workspaceForLocalRequest(c, svc); err != nil {
			fail(c, http.StatusUnauthorized, err)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20))
		if err != nil {
			fail(c, http.StatusBadRequest, errors.New("本地模型配置读取失败"))
			return
		}
		var envelope struct {
			Config           json.RawMessage `json:"config"`
			ExpectedRevision *int64          `json:"expectedRevision"`
		}
		if err := json.Unmarshal(body, &envelope); err != nil || len(envelope.Config) == 0 || string(envelope.Config) == "null" {
			fail(c, http.StatusBadRequest, errors.New("本地模型配置格式错误"))
			return
		}
		if access == modelConfigAccessUser {
			user, err := currentUser(c, svc)
			if err != nil {
				failService(c, err)
				return
			}
			var config map[string]any
			if err := json.Unmarshal(envelope.Config, &config); err != nil || config == nil {
				fail(c, http.StatusBadRequest, errors.New("用户模型配置格式错误"))
				return
			}
			revision, err := svc.SaveUserModelConfig(user.ID, config, envelope.ExpectedRevision)
			if errors.Is(err, app.ErrUserModelConfigInvalid) {
				fail(c, http.StatusBadRequest, err)
				return
			}
			if errors.Is(err, app.ErrModelConfigRevisionConflict) {
				fail(c, http.StatusConflict, err)
				return
			}
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"saved": true, "revision": revision})
			return
		}
		envelope.Config = preserveManagedModelConfig(c, svc, envelope.Config)
		providerConfig := requestProviderConfig(c, svc)
		if versioned, supportsVersioning := providerConfig.(VersionedProviderConfig); supportsVersioning && envelope.ExpectedRevision != nil {
			revision, err := versioned.SaveLocalModelConfigRevision(envelope.Config, *envelope.ExpectedRevision)
			if errors.Is(err, workspace.ErrProviderConfigRevisionConflict) {
				fail(c, http.StatusConflict, err)
				return
			}
			if err != nil {
				failService(c, err)
				return
			}
			ok(c, gin.H{"saved": true, "revision": revision})
			return
		}
		if err := providerConfig.SaveLocalModelConfig(envelope.Config); err != nil {
			failService(c, err)
			return
		}
		ok(c, gin.H{"saved": true})
	})
}

// redactUserModelConfig 按账号私有配置的红acted 视图返回。
//
// 与平台配置不同，这里的渠道是用户自己的：Key 只回占位符，保存时由
// workspace.PreserveSecretsForStore 换回真实值，避免前端读到别人的凭证或把自己的
// 凭证冲掉。
func redactUserModelConfig(config map[string]any) map[string]any {
	encoded, err := json.Marshal(config)
	if err != nil {
		return config
	}
	var copy map[string]any
	if err := json.Unmarshal(encoded, &copy); err != nil {
		return config
	}
	workspace.RedactSecretsForStore(copy)
	return copy
}

func redactModelConfig(c *gin.Context, svc *app.Service, config map[string]any) map[string]any {
	managed := false
	if connection, err := requestBeefAPI(c, svc); err == nil && connection != nil {
		managed = connection.HasManagedCredential()
		return connection.RedactConfig(config)
	}
	return beefapi.RedactConfig(config, managed)
}

func preserveManagedModelConfig(c *gin.Context, svc *app.Service, raw json.RawMessage) json.RawMessage {
	var incoming map[string]any
	if err := json.Unmarshal(raw, &incoming); err != nil {
		return raw
	}
	existing := map[string]any{}
	providerConfig := requestProviderConfig(c, svc)
	if versioned, ok := providerConfig.(VersionedProviderConfig); ok {
		if effective, _, err := versioned.LoadEffectiveModelConfig(); err == nil {
			existing = effective.Config
		}
	}
	managed := false
	if connection, err := requestBeefAPI(c, svc); err == nil && connection != nil {
		managed = connection.HasManagedCredential()
		connection.PreserveWrite(incoming, existing)
	} else {
		beefapi.PreserveManagedChannel(incoming, existing, managed)
	}
	encoded, err := json.Marshal(incoming)
	if err != nil {
		return raw
	}
	return encoded
}

func workspaceForLocalRequest(c *gin.Context, svc *app.Service) (workspace.Context, error) {
	if scope, err := CurrentWorkspace(c); err == nil {
		return scope, nil
	}
	if svc.IsLocalMode() {
		return workspace.Context{ID: "local"}, nil
	}
	return workspace.Context{}, errors.New("本地工作区未初始化")
}
