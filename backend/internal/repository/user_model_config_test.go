package repository

import (
	"errors"
	"testing"

	"infinite-canvas/backend/internal/model"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func newUserModelConfigTestRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := db.DB(); err == nil {
		sqlDB.SetMaxOpenConns(1)
	}
	if err := db.AutoMigrate(&model.UserModelConfig{}); err != nil {
		t.Fatal(err)
	}
	return New(db)
}

func TestSaveUserModelConfigCreatesAndBumpsRevision(t *testing.T) {
	repo := newUserModelConfigTestRepo(t)

	missing, err := repo.UserModelConfig("user-1")
	if err != nil || missing != nil {
		t.Fatalf("首次读取应返回 nil，实际 %#v, %v", missing, err)
	}

	revision, err := repo.SaveUserModelConfig("user-1", []byte("first"), nil)
	if err != nil || revision != 1 {
		t.Fatalf("首次保存 revision = %d, err = %v", revision, err)
	}
	revision, err = repo.SaveUserModelConfig("user-1", []byte("second"), nil)
	if err != nil || revision != 2 {
		t.Fatalf("第二次保存 revision = %d, err = %v", revision, err)
	}
	row, err := repo.UserModelConfig("user-1")
	if err != nil || row == nil || string(row.Document) != "second" || row.Revision != 2 {
		t.Fatalf("读取结果 = %#v, %v", row, err)
	}
}

func TestSaveUserModelConfigRejectsStaleRevision(t *testing.T) {
	repo := newUserModelConfigTestRepo(t)
	if _, err := repo.SaveUserModelConfig("user-1", []byte("first"), nil); err != nil {
		t.Fatal(err)
	}

	stale := int64(0)
	revision, err := repo.SaveUserModelConfig("user-1", []byte("stale"), &stale)
	if !errors.Is(err, ErrUserModelConfigRevisionConflict) {
		t.Fatalf("旧版本写入应冲突，实际 err = %v", err)
	}
	if revision != 1 {
		t.Fatalf("冲突时应回当前版本 1，实际 %d", revision)
	}
	current := int64(1)
	if _, err := repo.SaveUserModelConfig("user-1", []byte("fresh"), &current); err != nil {
		t.Fatalf("当前版本写入失败: %v", err)
	}
	row, _ := repo.UserModelConfig("user-1")
	if row == nil || string(row.Document) != "fresh" {
		t.Fatalf("冲突后应按新版本写入，实际 %#v", row)
	}
}

func TestUserModelConfigIsolatedByUser(t *testing.T) {
	repo := newUserModelConfigTestRepo(t)
	if _, err := repo.SaveUserModelConfig("user-1", []byte("one"), nil); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.SaveUserModelConfig("user-2", []byte("two"), nil); err != nil {
		t.Fatal(err)
	}
	one, _ := repo.UserModelConfig("user-1")
	two, _ := repo.UserModelConfig("user-2")
	if one == nil || two == nil || string(one.Document) != "one" || string(two.Document) != "two" {
		t.Fatalf("两个账号的配置串了：%#v / %#v", one, two)
	}
}
