package model

import "time"

// UserModelConfig 是托管形态下某个账号私有的模型渠道配置。
//
// 平台渠道改一行会影响所有账号，因此不能把用户自带 Key 的渠道写进平台配置；
// 这里按账号隔离，Document 存的是与桌面版同构的模型配置快照（已加密）。
type UserModelConfig struct {
	UserID    string    `json:"userId" gorm:"primaryKey;size:36"`
	Document  []byte    `json:"-" gorm:"type:blob;not null"`
	Revision  int64     `json:"revision" gorm:"not null;default:0"`
	UpdatedAt time.Time `json:"updatedAt"`
}
