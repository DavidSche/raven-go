package integration

import (
	"errors"
	"testing"
)

// ==================== Mock Driver ====================

type mockDriverForTest struct {
	typeStr  string
	startErr error
	stopErr  error
	started  bool
	stopped  bool
}

func (m *mockDriverForTest) Type() string { return m.typeStr }
func (m *mockDriverForTest) Start() error { m.started = true; return m.startErr }
func (m *mockDriverForTest) Stop() error  { m.stopped = true; return m.stopErr }

// ==================== NewDriverRegistry 测试 ====================

func TestNewDriverRegistry(t *testing.T) {
	r := NewDriverRegistry()
	if r == nil {
		t.Fatal("NewDriverRegistry returned nil")
	}
	if r.factories == nil {
		t.Error("factories map is nil")
	}
}

// ==================== Register 测试 ====================

func TestDriverRegistry_Register(t *testing.T) {
	r := NewDriverRegistry()

	r.Register("mock_type", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "mock_type"}, nil
	})

	types := r.ListTypes()
	if len(types) != 1 || types[0] != "mock_type" {
		t.Errorf("ListTypes = %v, want [mock_type]", types)
	}
}

func TestDriverRegistry_Register_Multiple(t *testing.T) {
	r := NewDriverRegistry()

	r.Register("type_a", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "type_a"}, nil
	})
	r.Register("type_b", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "type_b"}, nil
	})

	types := r.ListTypes()
	if len(types) != 2 {
		t.Errorf("ListTypes count = %d, want 2", len(types))
	}
}

func TestDriverRegistry_Register_Overwrite(t *testing.T) {
	r := NewDriverRegistry()

	r.Register("dup", func(_ map[string]any, _ *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "v1"}, nil
	})
	r.Register("dup", func(_ map[string]any, _ *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "v2"}, nil
	})

	// Overwrite — only one factory should exist
	types := r.ListTypes()
	if len(types) != 1 {
		t.Errorf("ListTypes after overwrite = %v, want 1 entry", types)
	}
}

// ==================== Create 测试 ====================

func TestDriverRegistry_Create(t *testing.T) {
	r := NewDriverRegistry()

	r.Register("mock", func(config map[string]any, service *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "mock"}, nil
	})

	d, err := r.Create("mock", nil, nil)
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if d == nil {
		t.Fatal("Create returned nil")
	}
	if d.Type() != "mock" {
		t.Errorf("Type = %q, want %q", d.Type(), "mock")
	}
}

func TestDriverRegistry_Create_UnknownType(t *testing.T) {
	r := NewDriverRegistry()

	d, err := r.Create("nonexistent", nil, nil)
	if err == nil {
		t.Fatal("Create should return error for unknown type")
	}
	if d != nil {
		t.Error("Create should return nil driver for unknown type")
	}
}

func TestDriverRegistry_Create_PassesConfig(t *testing.T) {
	r := NewDriverRegistry()

	var capturedConfig map[string]any
	r.Register("echo", func(config map[string]any, service *InferenceService) (Driver, error) {
		capturedConfig = config
		return &mockDriverForTest{typeStr: "echo"}, nil
	})

	config := map[string]any{"key": "value", "num": float64(42)}
	d, err := r.Create("echo", config, nil)
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if d == nil {
		t.Fatal("Create returned nil")
	}
	if capturedConfig["key"] != "value" {
		t.Errorf("passed config key = %v, want %q", capturedConfig["key"], "value")
	}
	if capturedConfig["num"] != float64(42) {
		t.Errorf("passed config num = %v, want 42", capturedConfig["num"])
	}
}

func TestDriverRegistry_Create_FactoryError(t *testing.T) {
	r := NewDriverRegistry()

	r.Register("faulty", func(config map[string]any, service *InferenceService) (Driver, error) {
		return nil, errors.New("factory init failed")
	})

	d, err := r.Create("faulty", nil, nil)
	if err == nil {
		t.Fatal("Create should return error when factory fails")
	}
	if d != nil {
		t.Error("Create should return nil on factory error")
	}
}

// ==================== ListTypes 测试 ====================

func TestDriverRegistry_ListTypes_Empty(t *testing.T) {
	r := NewDriverRegistry()

	types := r.ListTypes()
	if types == nil {
		t.Error("ListTypes should return non-nil empty slice")
	}
	if len(types) != 0 {
		t.Errorf("ListTypes count = %d, want 0", len(types))
	}
}

func TestDriverRegistry_ListTypes_AfterClear(t *testing.T) {
	r := NewDriverRegistry()
	r.Register("a", func(_ map[string]any, _ *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "a"}, nil
	})
	r.Register("b", func(_ map[string]any, _ *InferenceService) (Driver, error) {
		return &mockDriverForTest{typeStr: "b"}, nil
	})

	if len(r.ListTypes()) != 2 {
		t.Errorf("ListTypes before = %d, want 2", len(r.ListTypes()))
	}

	// Reset factories directly for test
	r.factories = make(map[string]DriverFactory)

	if len(r.ListTypes()) != 0 {
		t.Errorf("ListTypes after clear = %d, want 0", len(r.ListTypes()))
	}
}
