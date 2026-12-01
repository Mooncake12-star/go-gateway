// Package model 定义与数据库表一一对应的 GORM 模型。
package model

import "time"

type User struct {
	ID           int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	Username     string    `gorm:"type:varchar(64);uniqueIndex;not null" json:"username"`
	PasswordHash string    `gorm:"type:varchar(255);not null" json:"-"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (User) TableName() string { return "users" }

type Link struct {
	ID         int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	ShortCode  string    `gorm:"type:varchar(16);uniqueIndex;not null;index" json:"short_code"`
	LongURL    string    `gorm:"type:varchar(2048);not null" json:"long_url"`
	CreatorID  int64     `gorm:"index;not null" json:"creator_id"`
	ClickCount int64     `gorm:"not null;default:0" json:"click_count"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func (Link) TableName() string { return "links" }
