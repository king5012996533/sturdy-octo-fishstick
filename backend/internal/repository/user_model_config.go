package repository

import (
	"errors"
	"strings"
	"time"

	"infinite-canvas/backend/internal/model"

	"gorm.io/gorm"
)

// ErrUserModelConfigRevisionConflict 表示客户端基于的版本已经不是最新版本。
//
// 头像是同一个人可能同时开两个标签页改渠道的场景：后写入的一方必须重新读取
// 再合并，不能拿旧快照覆盖掉另一个标签页刚填好的 Key。
var ErrUserModelConfigRevisionConflict = errors.New("用户模型配置已被其他写入更新")

// UserModelConfig 读取一个账号的私有模型配置；从未保存过时返回 nil。
func (r *Repository) UserModelConfig(userID string) (*model.UserModelConfig, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return nil, errors.New("用户 ID 不能为空")
	}
	var item model.UserModelConfig
	err := r.db.First(&item, "user_id = ?", userID).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &item, nil
}

// SaveUserModelConfig 写入一个账号的私有模型配置，返回新的 revision。
//
// 有 expectedRevision 时走条件更新：并发写入只有一个能成功，另一个收到冲突。
// 没有时按当前 revision 自增，仍用 revision 条件兜住"读与写之间别人插入"的竞态。
func (r *Repository) SaveUserModelConfig(userID string, document []byte, expectedRevision *int64) (int64, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return 0, errors.New("用户 ID 不能为空")
	}
	current, err := r.UserModelConfig(userID)
	if err != nil {
		return 0, err
	}
	currentRevision := int64(0)
	if current != nil {
		currentRevision = current.Revision
	}
	if expectedRevision != nil && *expectedRevision != currentRevision {
		return currentRevision, ErrUserModelConfigRevisionConflict
	}
	next := currentRevision + 1
	now := time.Now()
	if current == nil {
		row := model.UserModelConfig{UserID: userID, Document: document, Revision: next, UpdatedAt: now}
		if err := r.db.Create(&row).Error; err != nil {
			// 并发首写：主键冲突说明另一个请求已经先建了行，按版本冲突返回，
			// 让客户端重新读一次再提交，而不是把后到的覆盖掉。
			if existing, readErr := r.UserModelConfig(userID); readErr == nil && existing != nil {
				return existing.Revision, ErrUserModelConfigRevisionConflict
			}
			return 0, err
		}
		return next, nil
	}
	result := r.db.Model(&model.UserModelConfig{}).
		Where("user_id = ? AND revision = ?", userID, currentRevision).
		Updates(map[string]any{"document": document, "revision": next, "updated_at": now})
	if result.Error != nil {
		return 0, result.Error
	}
	if result.RowsAffected != 1 {
		return currentRevision, ErrUserModelConfigRevisionConflict
	}
	return next, nil
}
