package errors

import (
	"errors"
	"net"
	"testing"
)

func TestErrorClass_String(t *testing.T) {
	tests := []struct {
		class ErrorClass
		want  string
	}{
		{Transient, "transient"},
		{Permanent, "permanent"},
		{Degraded, "degraded"},
		{ErrorClass(99), "unknown"},
	}
	for _, tt := range tests {
		if got := tt.class.String(); got != tt.want {
			t.Errorf("ErrorClass(%d).String() = %q, want %q", tt.class, got, tt.want)
		}
	}
}

func TestClassifiedError_Error(t *testing.T) {
	inner := errors.New("disk full")
	ce := &ClassifiedError{
		Inner:     inner,
		Class:     Permanent,
		Component: "storage",
		Retryable: false,
	}
	errMsg := ce.Error()
	expected := "[permanent:storage] disk full"
	if errMsg != expected {
		t.Errorf("Error() = %q, want %q", errMsg, expected)
	}
}

func TestClassifiedError_Error_AllClasses(t *testing.T) {
	inner := errors.New("test")
	tests := []struct {
		class    ErrorClass
		comp     string
		expected string
	}{
		{Transient, "net", "[transient:net] test"},
		{Permanent, "auth", "[permanent:auth] test"},
		{Degraded, "decoder", "[degraded:decoder] test"},
	}
	for _, tt := range tests {
		ce := &ClassifiedError{Inner: inner, Class: tt.class, Component: tt.comp}
		if got := ce.Error(); got != tt.expected {
			t.Errorf("expected %q, got %q", tt.expected, got)
		}
	}
}

func TestClassifiedError_Unwrap(t *testing.T) {
	inner := errors.New("original")
	ce := &ClassifiedError{Inner: inner}

	if ce.Unwrap() != inner {
		t.Error("Unwrap() should return the inner error")
	}
}

func TestClassifiedError_ErrorsIs(t *testing.T) {
	inner := errors.New("sentinel")
	ce := &ClassifiedError{Inner: inner}

	if !errors.Is(ce, inner) {
		t.Error("errors.Is should unwrap to inner error")
	}
}

func TestClassifiedError_ErrorsAs(t *testing.T) {
	inner := &net.AddrError{Err: "dns", Addr: "example.com"}
	ce := &ClassifiedError{Inner: inner}

	var addrErr *net.AddrError
	if !errors.As(ce, &addrErr) {
		t.Error("errors.As should unwrap to inner error type")
	}
	if addrErr.Err != "dns" {
		t.Errorf("unwrapped error = %+v", addrErr)
	}
}

func TestClassify_NilError(t *testing.T) {
	if ce := Classify(nil, "test"); ce != nil {
		t.Errorf("expected nil, got %v", ce)
	}
}

func TestClassify_AlreadyClassified(t *testing.T) {
	original := &ClassifiedError{
		Inner:     errors.New("test"),
		Class:     Permanent,
		Component: "original_comp",
		Retryable: false,
	}
	result := Classify(original, "new_comp")
	if result != original {
		t.Error("Classify should return the same *ClassifiedError unchanged")
	}
	if result.Component != "original_comp" {
		t.Error("Classify should not modify component on already-classified error")
	}
}

func TestClassify_Permanent_ByContent(t *testing.T) {
	permanentMessages := []struct {
		msg  string
		comp string
	}{
		{"401 Unauthorized", "rtsp"},
		{"RTSP: 404 Not Found", "rtsp"},
		{"server returned 403", "rtsp"},
		{"authentication failed", "auth"},
		{"no such file or directory", "file"},
		{"permission denied", "perm"},
		{"not found", "search"},
		{"invalid argument", "arg"},
		{"channel not found", "channel"},
	}
	for _, tt := range permanentMessages {
		t.Run(tt.msg, func(t *testing.T) {
			ce := Classify(errors.New(tt.msg), tt.comp)
			if ce.Class != Permanent {
				t.Errorf("expected Permanent, got %s: %s", ce.Class, ce.Error())
			}
			if ce.Retryable {
				t.Error("expected Retryable=false for Permanent error")
			}
		})
	}
}

func TestClassify_Permanent_ByOsPermission(t *testing.T) {
	// os.ErrPermission matches os.IsPermission
	ce := Classify(errors.New("permission denied"), "test")
	if ce.Class != Permanent {
		t.Errorf("expected Permanent, got %s", ce.Class)
	}
}

func TestClassify_Degraded_ByContent(t *testing.T) {
	tests := []string{
		"corrupt data",
		"invalid packet",
		"concealing errors",
		"error concealing",
		"missing reference",
		"partial frame",
		"queue full",
		"frame queue is full",
		"result queue full",
		"dropping frame",
		"deadline exceeded",
		"context canceled",
		"sample dropped",
	}
	for _, msg := range tests {
		t.Run(msg, func(t *testing.T) {
			ce := Classify(errors.New(msg), "decoder")
			if ce.Class != Degraded {
				t.Errorf("expected Degraded, got %s: %s", ce.Class, ce.Error())
			}
			if ce.Retryable {
				t.Error("expected Retryable=false for Degraded error")
			}
		})
	}
}

func TestClassify_Transient_Default(t *testing.T) {
	ce := Classify(errors.New("temporary network glitch"), "network")
	if ce.Class != Transient {
		t.Errorf("expected Transient (default), got %s", ce.Class)
	}
	if !ce.Retryable {
		t.Error("expected Retryable=true for Transient error")
	}
	if ce.Component != "network" {
		t.Errorf("expected component %q, got %q", "network", ce.Component)
	}
}

func TestClassify_ComponentTracking(t *testing.T) {
	ce := Classify(errors.New("something broke"), "my_component")
	if ce.Component != "my_component" {
		t.Errorf("Component = %q, want %q", ce.Component, "my_component")
	}
}

func TestClassify_TransientVsPermanentPriority(t *testing.T) {
	// "permission" triggers permanent even if it also matches "frame"
	ce := Classify(errors.New("permission denied while decoding frame"), "test")
	if ce.Class != Permanent {
		t.Errorf("Permanent patterns should take priority over degraded: got %s", ce.Class)
	}
}

func TestIsTransient(t *testing.T) {
	ce := &ClassifiedError{Class: Transient}
	if !IsTransient(ce) {
		t.Error("IsTransient should return true for Transient")
	}
	if IsTransient(&ClassifiedError{Class: Permanent}) {
		t.Error("IsTransient should return false for Permanent")
	}
	if IsTransient(&ClassifiedError{Class: Degraded}) {
		t.Error("IsTransient should return false for Degraded")
	}
	// Non-classified error
	if IsTransient(errors.New("raw")) {
		t.Error("IsTransient should return false for non-classified error")
	}
}

func TestIsPermanent(t *testing.T) {
	if !IsPermanent(&ClassifiedError{Class: Permanent}) {
		t.Error("IsPermanent should return true for Permanent")
	}
	if IsPermanent(&ClassifiedError{Class: Transient}) {
		t.Error("IsPermanent should return false for Transient")
	}
	if IsPermanent(&ClassifiedError{Class: Degraded}) {
		t.Error("IsPermanent should return false for Degraded")
	}
	// Non-classified error
	if IsPermanent(errors.New("raw")) {
		t.Error("IsPermanent should return false for non-classified error")
	}
}

func TestIsDegraded(t *testing.T) {
	if !IsDegraded(&ClassifiedError{Class: Degraded}) {
		t.Error("IsDegraded should return true for Degraded")
	}
	if IsDegraded(&ClassifiedError{Class: Transient}) {
		t.Error("IsDegraded should return false for Transient")
	}
	if IsDegraded(&ClassifiedError{Class: Permanent}) {
		t.Error("IsDegraded should return false for Permanent")
	}
	// Non-classified error
	if IsDegraded(errors.New("raw")) {
		t.Error("IsDegraded should return false for non-classified error")
	}
}

func TestIsRetryable_Classified(t *testing.T) {
	tests := []struct {
		name      string
		ce        *ClassifiedError
		retryable bool
	}{
		{"transient", &ClassifiedError{Class: Transient, Retryable: true}, true},
		{"permanent", &ClassifiedError{Class: Permanent, Retryable: false}, false},
		{"degraded", &ClassifiedError{Class: Degraded, Retryable: false}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := IsRetryable(tt.ce); got != tt.retryable {
				t.Errorf("IsRetryable = %v, want %v", got, tt.retryable)
			}
		})
	}
}

func TestIsRetryable_NonClassified(t *testing.T) {
	// Non-classified errors default to retryable
	if !IsRetryable(errors.New("generic error")) {
		t.Error("non-classified error should be retryable by default")
	}

	// Permanent content → not retryable
	if IsRetryable(errors.New("authentication failed")) {
		t.Error("permanent content should make error non-retryable")
	}

	// Network timeout → retryable
	netErr := &net.DNSError{Name: "example.com", IsTimeout: true}
	if !IsRetryable(netErr) {
		t.Error("network timeout should be retryable")
	}
}

func TestIsRetryable_NetworkTimeout(t *testing.T) {
	timeoutErr := &fakeTimeoutError{msg: "timeout", timeout: true}
	if !IsRetryable(timeoutErr) {
		t.Error("network timeout should be retryable")
	}

	nonTimeoutErr := &fakeTimeoutError{msg: "refused", timeout: false}
	if !IsRetryable(nonTimeoutErr) {
		t.Error("non-timeout network error should default to retryable")
	}
}

type fakeTimeoutError struct {
	msg     string
	timeout bool
}

func (e *fakeTimeoutError) Error() string   { return e.msg }
func (e *fakeTimeoutError) Timeout() bool   { return e.timeout }
func (e *fakeTimeoutError) Temporary() bool { return false }

func TestWrapTransient(t *testing.T) {
	inner := errors.New("original")
	ce := WrapTransient(inner, "comp1")

	if ce.Inner != inner {
		t.Error("WrapTransient: Inner mismatch")
	}
	if ce.Class != Transient {
		t.Errorf("expected Transient, got %s", ce.Class)
	}
	if ce.Component != "comp1" {
		t.Errorf("expected component 'comp1', got %q", ce.Component)
	}
	if !ce.Retryable {
		t.Error("expected Retryable=true")
	}
}

func TestWrapPermanent(t *testing.T) {
	inner := errors.New("original")
	ce := WrapPermanent(inner, "comp2")

	if ce.Class != Permanent {
		t.Errorf("expected Permanent, got %s", ce.Class)
	}
	if ce.Retryable {
		t.Error("expected Retryable=false")
	}
}

func TestWrapDegraded(t *testing.T) {
	inner := errors.New("original")
	ce := WrapDegraded(inner, "comp3")

	if ce.Class != Degraded {
		t.Errorf("expected Degraded, got %s", ce.Class)
	}
	if ce.Retryable {
		t.Error("expected Retryable=false")
	}
}

func TestWrapFunctions_WithNilError(t *testing.T) {
	// This tests the behavior (not necessarily desired, but documents current behavior)
	ce := WrapTransient(nil, "comp")
	if ce == nil {
		t.Fatal("WrapTransient(nil) should not return nil")
	}
	if ce.Inner != nil {
		t.Error("expected Inner to be nil")
	}
	if ce.Class != Transient {
		t.Errorf("expected Transient, got %s", ce.Class)
	}
}

func TestClassify_IsPermanentEdgeCases(t *testing.T) {
	t.Run("RTSP 401 exact", func(t *testing.T) {
		ce := Classify(errors.New("RTSP: 401 Unauthorized"), "test")
		if ce.Class != Permanent {
			t.Errorf("expected Permanent, got %s", ce.Class)
		}
	})

	t.Run("RTSP 404 exact", func(t *testing.T) {
		ce := Classify(errors.New("rtsp: 404 not found"), "test")
		if ce.Class != Permanent {
			t.Errorf("expected Permanent, got %s", ce.Class)
		}
	})

	t.Run("permission denied exact", func(t *testing.T) {
		ce := Classify(errors.New("permission denied"), "test")
		if ce.Class != Permanent {
			t.Errorf("expected Permanent, got %s", ce.Class)
		}
	})
}

func TestClassify_IsDegradedEdgeCases(t *testing.T) {
	t.Run("substring inside larger msg", func(t *testing.T) {
		ce := Classify(errors.New("something about corrupt data found"), "test")
		if ce.Class != Degraded {
			t.Errorf("expected Degraded, got %s", ce.Class)
		}
	})
}

func TestClassify_TransientEdgeCases(t *testing.T) {
	t.Run("empty message", func(t *testing.T) {
		ce := Classify(errors.New(""), "test")
		if ce.Class != Transient {
			t.Errorf("expected Transient, got %s", ce.Class)
		}
	})

	t.Run("unknown network error", func(t *testing.T) {
		ce := Classify(&net.DNSError{Name: "unknown.host", IsNotFound: true}, "dns")
		// DNS not-found is not in the permanent/degraded list, so defaults to transient
		if ce.Class != Transient {
			t.Errorf("expected Transient (default), got %s", ce.Class)
		}
	})
}

func TestClassify_FromPkgErrors(t *testing.T) {
	// Verify real errors from the errors package
	ce := Classify(errors.New("context canceled"), "test")
	if ce.Class != Degraded {
		t.Errorf("expected Degraded for 'context canceled', got %s", ce.Class)
	}
}
