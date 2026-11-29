package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"infinite-canvas/backend/internal/bootstrap"
	"infinite-canvas/backend/internal/hosted"
	"infinite-canvas/backend/internal/httpcors"

	"github.com/gin-gonic/gin"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	dataDir := env("CANVAS_BACKEND_DATA_DIR", "data")
	autoMigrate, err := envBool("CANVAS_AUTO_MIGRATE", true)
	if err != nil {
		return err
	}
	corsMiddleware, err := httpcors.Middleware()
	if err != nil {
		return err
	}
	workerTimeout, err := envDuration("CANVAS_SHUTDOWN_TIMEOUT", 10*time.Minute)
	if err != nil {
		return err
	}
	cookieSecure, err := envBool("CANVAS_AUTH_COOKIE_SECURE", false)
	if err != nil {
		return err
	}
	devEchoCode, err := envBool("CANVAS_AUTH_DEV_ECHO_CODE", false)
	if err != nil {
		return err
	}
	hostedAuth, err := envRequiredBool("CANVAS_HOSTED_AUTH")
	if err != nil {
		return err
	}
	listenAddr := resolveListenAddr(hostedAuth)
	factory, err := hostedFactory(hosted.Options{
		DatabaseDriver: env("CANVAS_AUTH_DATABASE_DRIVER", ""),
		DatabaseURL:    strings.TrimSpace(os.Getenv("CANVAS_AUTH_DATABASE_URL")),
		StateSecret:    strings.TrimSpace(os.Getenv("CANVAS_AUTH_STATE_SECRET")),
		CookieSecure:   cookieSecure,
		DevEchoCode:    devEchoCode,
	}, hostedAuth)
	if err != nil {
		return err
	}
	runtime, err := bootstrap.Open(ctx, bootstrap.Config{
		Profile:          bootstrap.ProfileServer,
		DataDir:          dataDir,
		DatabaseDriver:   env("CANVAS_DATABASE_DRIVER", "sqlite"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		ListenAddr:       listenAddr,
		AutoMigrate:      autoMigrate,
		ShutdownTimeout:  workerTimeout,
		RouterMiddleware: []gin.HandlerFunc{corsMiddleware},
		HostedFactory:    factory,
	})
	if err != nil {
		return err
	}
	if err := runtime.Start(); err != nil {
		_ = runtime.Close(context.Background())
		return err
	}
	log.Printf("backend listening on %s (hosted auth: %t)", listenAddr, hostedAuth)

	var serveFailure error
	select {
	case <-ctx.Done():
	case err, ok := <-runtime.Errors():
		if ok && err != nil {
			serveFailure = err
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), workerTimeout+30*time.Second)
	defer cancel()
	if err := errors.Join(serveFailure, runtime.Close(shutdownCtx)); err != nil {
		return err
	}
	log.Printf("backend stopped gracefully")
	return nil
}

func env(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
}

// envRequiredBool 读取必须显式设置的布尔开关。
//
// 决定安全边界的开关不能有默认值：升级时漏配一个变量就悄悄改变边界，比启动失败危险
// 得多。这里没有设置就报错，让运维明确选择运行模式。
func envRequiredBool(key string) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return false, fmt.Errorf("%s 未设置：必须显式选择运行模式（true 启用托管登录，false 进入单工作区模式）", key)
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s 必须是 true 或 false", key)
	}
	return parsed, nil
}

// resolveListenAddr 决定监听地址。
//
// 单工作区模式没有登录闸门，默认只监听回环地址，避免一个无认证实例被误挂到公网；
// 托管形态保持原来的 :8080（容器与反向代理环境需要监听全部网卡）。
func resolveListenAddr(hostedAuth bool) string {
	if configured := strings.TrimSpace(os.Getenv("CANVAS_BACKEND_ADDR")); configured != "" {
		return configured
	}
	if hostedAuth {
		return ":8080"
	}
	return "127.0.0.1:8080"
}

func envBool(key string, fallback bool) (bool, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s 必须是 true 或 false", key)
	}
	return parsed, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value := strings.TrimSpace(os.Getenv(key))
	if value == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(value)
	if err != nil || parsed <= 0 {
		return 0, fmt.Errorf("%s 必须是正数时长，例如 10m", key)
	}
	return parsed, nil
}

// allowedOrigin 保留给本入口的测试使用，策略本体在 internal/httpcors。
func allowedOrigin(c *gin.Context, origin string) bool {
	return httpcors.AllowedFromEnv(c.Request, origin)
}

// hostedFactory 按显式开关装配托管能力。
//
// 这里必须 fail-fast：托管形态下缺账号库会让服务退回单工作区模式，公网上就是一个
// 不需要登录、却能照常调用上游渠道的共享工作区。宁可起不来，也不能悄悄降级——所以
// "启用托管但没配账号库"是启动错误，而不是回退。
//
// 桌面版不读这个开关、也不注入工厂，认证代码因此不会进入桌面二进制。
func hostedFactory(options hosted.Options, enabled bool) (bootstrap.HostedFactory, error) {
	if !enabled {
		return nil, nil
	}
	if strings.TrimSpace(options.DatabaseURL) == "" {
		return nil, errors.New("已启用托管登录（CANVAS_HOSTED_AUTH=true）但缺少 CANVAS_AUTH_DATABASE_URL：拒绝以无登录的单工作区模式启动")
	}
	return func(deps bootstrap.HostedDeps) (bootstrap.HostedExtension, error) {
		return hosted.New(deps, options)
	}, nil
}
