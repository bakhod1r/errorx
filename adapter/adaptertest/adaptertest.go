// Package adaptertest is the conformance suite every driver adapter runs
// against. It pins the behavior callers rely on regardless of which adapter
// they imported, so a new adapter cannot quietly diverge.
package adaptertest

import (
	"errors"
	"strings"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"
)

// HandleFunc is the signature every adapter's HandleError shares.
type HandleFunc func(err error, resource string, extra map[string]any) *errorx.AppError

// Case is one driver error and the code it must classify into.
type Case struct {
	// Name identifies the case in test output.
	Name string
	// Err is the error the driver would return.
	Err error
	// WantCode is the errorx code Handle must produce.
	WantCode string
	// WantRetryable asserts the registry's verdict for WantCode. A
	// classification is only useful if it drives the retry decision correctly,
	// and getting this backwards is the expensive kind of wrong.
	WantRetryable bool
}

// Suite describes an adapter under test.
type Suite struct {
	// Handle is the adapter's HandleError.
	Handle HandleFunc
	// ResourceKey is the field name the resource argument lands under, e.g.
	// "key" or "table". Empty means the adapter discards it.
	ResourceKey string
	// UnknownErr is an error the adapter cannot classify, used to check the
	// fallback path. It must not be one the adapter recognizes.
	UnknownErr error
	// FallbackCode is the code UnknownErr must produce.
	FallbackCode string
	// Cases are the adapter's own classification cases.
	Cases []Case

	// SkipSourceCheck exempts an adapter from the source-frame check.
	//
	// It exists for the adapters written before the shared Spec, which call
	// errorx.AutoSource from inside their own handlers and so report their own
	// frame instead of the caller's. That is a defect those adapters carry, not
	// a licence for new ones: an adapter built on Spec gets this right for free
	// and must not set this field.
	SkipSourceCheck bool
}

// Run executes the full conformance suite.
func Run(t *testing.T, s Suite) {
	t.Helper()

	t.Run("NilErrorReturnsNil", func(t *testing.T) { testNil(t, s) })
	t.Run("Classification", func(t *testing.T) { testClassification(t, s) })
	t.Run("Fallback", func(t *testing.T) { testFallback(t, s) })
	t.Run("WrapsOriginal", func(t *testing.T) { testWrapsOriginal(t, s) })
	t.Run("ExtraFieldsCarried", func(t *testing.T) { testExtraFields(t, s) })
	t.Run("ResourceRecorded", func(t *testing.T) { testResource(t, s) })
	t.Run("SourceIsCaller", func(t *testing.T) { testSource(t, s) })
	t.Run("NoDriverTextInDetails", func(t *testing.T) { testNoDriverTextInDetails(t, s) })
}

// testNil pins the contract that lets callers write
// `return adapter.HandleError(err, ...)` without a nil check first.
func testNil(t *testing.T, s Suite) {
	t.Helper()
	if got := s.Handle(nil, "res", nil); got != nil {
		t.Fatalf("Handle(nil) = %v, want nil", got)
	}
}

func testClassification(t *testing.T, s Suite) {
	t.Helper()
	for _, c := range s.Cases {
		t.Run(c.Name, func(t *testing.T) {
			appErr := s.Handle(c.Err, "res", nil)
			if appErr == nil {
				t.Fatalf("Handle(%v) = nil, want an AppError", c.Err)
			}
			if appErr.Type != c.WantCode {
				t.Errorf("code = %q, want %q", appErr.Type, c.WantCode)
			}
			if got := errorx.IsRetryable(appErr.Type); got != c.WantRetryable {
				t.Errorf("IsRetryable(%q) = %v, want %v", appErr.Type, got, c.WantRetryable)
			}
			if appErr.HTTPStatus == 0 {
				t.Errorf("code %q has no HTTP status: it was never registered", appErr.Type)
			}
			if appErr.Code == "" || appErr.Code == "9999" {
				t.Errorf("code %q has no numeric code (got %q): it was never registered",
					appErr.Type, appErr.Code)
			}
		})
	}
}

func testFallback(t *testing.T, s Suite) {
	t.Helper()
	if s.UnknownErr == nil {
		t.Skip("suite declares no UnknownErr")
	}
	appErr := s.Handle(s.UnknownErr, "res", nil)
	if appErr == nil {
		t.Fatal("Handle(unknown) = nil, want the fallback AppError")
	}
	if appErr.Type != s.FallbackCode {
		t.Errorf("fallback code = %q, want %q", appErr.Type, s.FallbackCode)
	}

	// The driver's text must survive, but in Fields — Details is serialized to
	// clients, and driver messages quote the values that caused the failure.
	got, _ := appErr.Fields[adapter.DriverErrorField].(string)
	if got == "" {
		t.Errorf("fallback dropped the driver's error text: Fields[%q] is empty",
			adapter.DriverErrorField)
	}
	if strings.Contains(appErr.Details, s.UnknownErr.Error()) {
		t.Errorf("fallback copied driver text into the client-facing Details: %q", appErr.Details)
	}
}

// testNoDriverTextInDetails checks the rule across every declared case, not
// only the fallback: a duplicate-key message quotes the colliding value, and an
// auth failure quotes the user name. Neither belongs in a response body.
func testNoDriverTextInDetails(t *testing.T, s Suite) {
	t.Helper()
	for _, c := range s.Cases {
		appErr := s.Handle(c.Err, "res", nil)
		if appErr == nil {
			continue
		}
		if appErr.Details != "" && strings.Contains(appErr.Details, c.Err.Error()) {
			t.Errorf("%s: Details echoes the driver error verbatim (%q); it is serialized to clients",
				c.Name, appErr.Details)
		}
	}
}

// testWrapsOriginal guards the property the whole library rests on: classifying
// an error must not sever errors.Is from the driver's own sentinels.
func testWrapsOriginal(t *testing.T, s Suite) {
	t.Helper()
	sentinel := errors.New("adaptertest sentinel")
	appErr := s.Handle(sentinel, "res", nil)
	if appErr == nil {
		t.Fatal("Handle(sentinel) = nil")
	}
	if !errors.Is(appErr, sentinel) {
		t.Error("errors.Is(appErr, original) = false: the chain was broken")
	}
}

func testExtraFields(t *testing.T, s Suite) {
	t.Helper()
	extra := map[string]any{"adaptertest_field": "carried", "user_id": 42}
	appErr := s.Handle(errors.New("boom"), "res", extra)
	if appErr == nil {
		t.Fatal("Handle = nil")
	}
	for k, want := range extra {
		got, ok := appErr.Fields[k]
		if !ok {
			t.Errorf("extra field %q was dropped", k)
			continue
		}
		if got != want {
			t.Errorf("field %q = %v, want %v", k, got, want)
		}
	}
}

func testResource(t *testing.T, s Suite) {
	t.Helper()
	if s.ResourceKey == "" {
		t.Skip("adapter discards the resource argument")
	}
	appErr := s.Handle(errors.New("boom"), "my-resource", nil)
	if appErr == nil {
		t.Fatal("Handle = nil")
	}
	if got := appErr.Fields[s.ResourceKey]; got != "my-resource" {
		t.Errorf("Fields[%q] = %v, want %q", s.ResourceKey, got, "my-resource")
	}
	// An empty resource must not leave an empty field behind, which would look
	// like a real resource named "" in the logs.
	appErr = s.Handle(errors.New("boom"), "", nil)
	if _, ok := appErr.Fields[s.ResourceKey]; ok {
		t.Errorf("empty resource still recorded Fields[%q]", s.ResourceKey)
	}
}

// testSource checks that the recorded source is this test function rather than
// somewhere inside the adapter. Getting this wrong makes every error in
// production point at the same useless line.
func testSource(t *testing.T, s Suite) {
	t.Helper()
	if s.SkipSourceCheck {
		t.Skip("adapter predates the shared Spec and reports its own frame")
	}
	appErr := s.Handle(errors.New("boom"), "res", nil)
	if appErr == nil {
		t.Fatal("Handle = nil")
	}
	fn, _ := appErr.Fields["function"].(string)
	if fn == "" || fn == "unknown" {
		t.Fatalf("no source function recorded (got %q)", fn)
	}
	if !strings.Contains(fn, "adaptertest") {
		t.Errorf("source function = %q, want the calling test: the adapter is "+
			"reporting its own frame", fn)
	}
}
