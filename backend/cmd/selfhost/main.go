// Command selfhost 是浏览器自托管（BYOK）入口。
//
// 它与托管入口 cmd/server 的关键差别：
//   - 不装配登录、计费、后台管理，HostedFactory 恒为 nil；
//   - 不要求 CANVAS_HOSTED_AUTH，默认只监听回环地址；
//   - 用户在自己的浏览器里配置模型渠道与 API Key。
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
	listenAddr := listenAddr()
	runtime, err := bootstrap.Open(ctx, bootstrap.Config{
		Profile:          bootstrap.ProfileServer,
		DataDir:          dataDir,
		DatabaseDriver:   env("CANVAS_DATABASE_DRIVER", "sqlite"),
		DatabaseURL:      os.Getenv("DATABASE_URL"),
		ListenAddr:       listenAddr,
		AutoMigrate:      autoMigrate,
		ShutdownTimeout:  workerTimeout,
		RouterMiddleware: []gin.HandlerFunc{corsMiddleware},
	})
	if err != nil {
		return err
	}
	if err := runtime.Start(); err != nil {
		_ = runtime.Close(context.Background())
		return err
	}
	log.Printf("self-hosted backend listening on %s", listenAddr)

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

// listenAddr 决定监听地址。自托管没有托管登录闸门，未显式配置时只监听回环，
// 避免把无认证实例误暴露到公网；容器内由 CANVAS_BACKEND_ADDR=:8080 打开。
func listenAddr() string {
	if configured := strings.TrimSpace(os.Getenv("CANVAS_BACKEND_ADDR")); configured != "" {
		return configured
	}
	return "127.0.0.1:8080"
}

func env(key string, fallback string) string {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	return value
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
