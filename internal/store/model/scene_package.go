package model

import (
	"encoding/json"
	"time"
)

// ScenePackageRecord 场景包导入记录
type ScenePackageRecord struct {
	ID            string          `json:"id"`
	PkgID         string          `json:"pkg_id"`
	Name          string          `json:"name"`
	Version       string          `json:"version"`
	SchemaVersion string          `json:"schema_version"`
	Description   string          `json:"description,omitempty"`
	Category      string          `json:"category,omitempty"`
	Thumbnail     string          `json:"thumbnail,omitempty"`
	Author        string          `json:"author,omitempty"`
	Tags          []string        `json:"tags,omitempty"`
	Manifest      json.RawMessage `json:"manifest"`
	Status        string          `json:"status"` // imported / disabled / active / deprecated / error
	FilePath      string          `json:"file_path"`
	Checksum      string          `json:"checksum"`
	IsBuiltin     bool            `json:"is_builtin"` // m11: 持久化标记内置包，避免前缀/tag 误判
	CreatedAt     time.Time       `json:"created_at"`
	UpdatedAt     time.Time       `json:"updated_at"`
}
