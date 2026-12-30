package cvat

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ============================================================
// AnnotateStore — 标注任务持久化存储（含 TTL 清理）
// ============================================================

// AnnotateStore 接口
type AnnotateStore interface {
	Save(ctx context.Context, handle *AnnotateHandle) error
	Get(ctx context.Context, id string) (*AnnotateHandle, error)
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, filter AnnotateFilter) ([]*AnnotateHandle, error)
	EnforceTTL(ctx context.Context, ttl time.Duration) (int, error)
}

// BoltAnnotateStore — 基于 BoltDB 风格的文件存储（简化实现，使用 JSON 文件）
// 生产环境可替换为 BoltDB/SQLite
type BoltAnnotateStore struct {
	dir string
	mu  sync.RWMutex
}

// NewBoltAnnotateStore 创建标注存储
func NewBoltAnnotateStore(dir string) (*BoltAnnotateStore, error) {
	storeDir := filepath.Join(dir, "annotate")
	if err := os.MkdirAll(storeDir, 0755); err != nil {
		return nil, fmt.Errorf("create annotate store dir: %w", err)
	}
	return &BoltAnnotateStore{dir: storeDir}, nil
}

func (s *BoltAnnotateStore) path(id string) string {
	return filepath.Join(s.dir, id+".json")
}

func (s *BoltAnnotateStore) Save(ctx context.Context, handle *AnnotateHandle) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(handle)
	if err != nil {
		return fmt.Errorf("marshal handle: %w", err)
	}
	return os.WriteFile(s.path(handle.ID), data, 0644)
}

func (s *BoltAnnotateStore) Get(ctx context.Context, id string) (*AnnotateHandle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := os.ReadFile(s.path(id))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read handle %s: %w", id, err)
	}

	var handle AnnotateHandle
	if err := json.Unmarshal(data, &handle); err != nil {
		return nil, fmt.Errorf("unmarshal handle %s: %w", id, err)
	}
	return &handle, nil
}

func (s *BoltAnnotateStore) Delete(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := os.Remove(s.path(id))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *BoltAnnotateStore) List(ctx context.Context, filter AnnotateFilter) ([]*AnnotateHandle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}

	result := make([]*AnnotateHandle, 0, len(entries))
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			continue
		}

		var handle AnnotateHandle
		if err := json.Unmarshal(data, &handle); err != nil {
			continue
		}

		if filter.Status != "" && handle.Status != filter.Status {
			continue
		}
		if filter.TaskID != 0 && handle.TaskID != filter.TaskID {
			continue
		}
		if filter.JobID != 0 && (handle.JobID == nil || *handle.JobID != filter.JobID) {
			continue
		}

		result = append(result, &handle)
	}
	return result, nil
}

func (s *BoltAnnotateStore) EnforceTTL(ctx context.Context, ttl time.Duration) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}

	deleted := 0
	now := time.Now()
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			continue
		}

		var handle AnnotateHandle
		if err := json.Unmarshal(data, &handle); err != nil {
			continue
		}

		// 仅清理已终止状态
		if handle.Status != AnnotateStatusCompleted &&
			handle.Status != AnnotateStatusCancelled &&
			handle.Status != AnnotateStatusFailed {
			continue
		}

		if handle.EndedAt != nil && now.Sub(*handle.EndedAt) > ttl {
			os.Remove(filepath.Join(s.dir, entry.Name()))
			deleted++
		}
	}
	return deleted, nil
}

// ============================================================
// CheckpointStore — 检查点存储接口
// ============================================================

// CheckpointStore 接口
type CheckpointStore interface {
	Save(ctx context.Context, cp *AnnotateCheckpoint) error
	Get(ctx context.Context, handleID string) (*AnnotateCheckpoint, error)
	Delete(ctx context.Context, handleID string) error
	ListRunning(ctx context.Context) ([]*AnnotateCheckpoint, error)
}

// FileCheckpointStore — 基于文件的检查点存储
type FileCheckpointStore struct {
	dir string
	mu  sync.RWMutex
}

// NewFileCheckpointStore 创建检查点存储
func NewFileCheckpointStore(dir string) (*FileCheckpointStore, error) {
	cpDir := filepath.Join(dir, "checkpoint")
	if err := os.MkdirAll(cpDir, 0755); err != nil {
		return nil, fmt.Errorf("create checkpoint store dir: %w", err)
	}
	return &FileCheckpointStore{dir: cpDir}, nil
}

func (s *FileCheckpointStore) path(handleID string) string {
	return filepath.Join(s.dir, handleID+".json")
}

func (s *FileCheckpointStore) Save(ctx context.Context, cp *AnnotateCheckpoint) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	data, err := json.Marshal(cp)
	if err != nil {
		return fmt.Errorf("marshal checkpoint: %w", err)
	}
	return os.WriteFile(s.path(cp.HandleID), data, 0644)
}

func (s *FileCheckpointStore) Get(ctx context.Context, handleID string) (*AnnotateCheckpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	data, err := os.ReadFile(s.path(handleID))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read checkpoint %s: %w", handleID, err)
	}

	var cp AnnotateCheckpoint
	if err := json.Unmarshal(data, &cp); err != nil {
		return nil, fmt.Errorf("unmarshal checkpoint %s: %w", handleID, err)
	}
	return &cp, nil
}

func (s *FileCheckpointStore) Delete(ctx context.Context, handleID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	err := os.Remove(s.path(handleID))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (s *FileCheckpointStore) ListRunning(ctx context.Context) ([]*AnnotateCheckpoint, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, err
	}

	var result []*AnnotateCheckpoint
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".json" {
			continue
		}

		data, err := os.ReadFile(filepath.Join(s.dir, entry.Name()))
		if err != nil {
			continue
		}

		var cp AnnotateCheckpoint
		if err := json.Unmarshal(data, &cp); err != nil {
			continue
		}

		if cp.Status == AnnotateStatusRunning || cp.Status == AnnotateStatusPending {
			result = append(result, &cp)
		}
	}
	return result, nil
}
