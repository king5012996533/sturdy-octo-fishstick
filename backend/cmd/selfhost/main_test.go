package main

import (
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestSelfhostDependencyBoundary 保证自托管二进制不链接托管登录、计费与后台实现。
func TestSelfhostDependencyBoundary(t *testing.T) {
	_, currentFile, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate backend module")
	}
	moduleRoot := filepath.Clean(filepath.Join(filepath.Dir(currentFile), "..", ".."))
	command := exec.Command("go", "list", "-deps", "./cmd/selfhost")
	command.Dir = moduleRoot
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("go list selfhost dependencies: %v\n%s", err, output)
	}

	dependencies := "\n" + string(output) + "\n"
	for _, forbidden := range []string{
		"infinite-canvas/backend/internal/hosted",
		"infinite-canvas/backend/internal/auth",
		"infinite-canvas/backend/internal/payment",
		"infinite-canvas/backend/payment-sdk",
		"gorm.io/driver/postgres",
		"github.com/redis/go-redis/v9",
	} {
		if strings.Contains(dependencies, "\n"+forbidden+"\n") {
			t.Errorf("selfhost dependency graph contains hosted infrastructure %q", forbidden)
		}
	}
}

func TestListenAddrDefaultsToLoopback(t *testing.T) {
	t.Setenv("CANVAS_BACKEND_ADDR", "")
	if got := listenAddr(); got != "127.0.0.1:8080" {
		t.Fatalf("default listen address = %q, want loopback", got)
	}
	t.Setenv("CANVAS_BACKEND_ADDR", ":8080")
	if got := listenAddr(); got != ":8080" {
		t.Fatalf("configured listen address = %q", got)
	}
}
