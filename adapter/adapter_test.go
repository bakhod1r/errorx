package adapter_test

import (
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"
	"github.com/bakhod1r/errorx/adapter/adaptertest"
)

// A stand-in driver: two sentinels a classifier can recognize by type, which is
// how real adapters should match.
var (
	errFakeTimeout = errors.New("fake driver: deadline exceeded")
	errFakeDup     = errors.New("fake driver: duplicate key")
)

var fakeSpec = adapter.Spec{
	ResourceKey: "table",
	Classify: []adapter.ClassifyFunc{
		adapter.Match(
			func(err error) bool { return errors.Is(err, errFakeTimeout) },
			adapter.Classification{
				Code:    errorx.ErrRepoTimeout,
				Message: "fake operation timed out",
				Details: "The operation exceeded its deadline",
				Fields:  map[string]any{"error_type": "timeout"},
			},
		),
		adapter.Match(
			func(err error) bool { return errors.Is(err, errFakeDup) },
			adapter.Classification{
				Code:    errorx.ErrRepoAlreadyExists,
				Message: "fake duplicate key",
			},
		),
	},
	Fallback: adapter.Classification{
		Code:    errorx.ErrRepoUnknown,
		Message: "fake operation failed",
	},
}

func handleFake(err error, table string, extra map[string]any) *errorx.AppError {
	return fakeSpec.Handle(err, table, extra)
}

func TestSpecConformance(t *testing.T) {
	adaptertest.Run(t, adaptertest.Suite{
		Handle:       handleFake,
		ResourceKey:  "table",
		UnknownErr:   errors.New("something nobody classified"),
		FallbackCode: errorx.ErrRepoUnknown,
		Cases: []adaptertest.Case{
			{
				Name:          "timeout",
				Err:           errFakeTimeout,
				WantCode:      errorx.ErrRepoTimeout,
				WantRetryable: true,
			},
			{
				Name:          "duplicate",
				Err:           errFakeDup,
				WantCode:      errorx.ErrRepoAlreadyExists,
				WantRetryable: false,
			},
		},
	})
}

func TestClassificationFieldsApplied(t *testing.T) {
	appErr := handleFake(errFakeTimeout, "users", nil)
	if got := appErr.Fields["error_type"]; got != "timeout" {
		t.Errorf(`Fields["error_type"] = %v, want "timeout"`, got)
	}
	if appErr.Details != "The operation exceeded its deadline" {
		t.Errorf("Details = %q, want the classification's text", appErr.Details)
	}
}

// The caller's own fields are merged last, so a repository can always correct
// what the adapter guessed rather than being stuck with it.
func TestExtraOverridesClassification(t *testing.T) {
	appErr := handleFake(errFakeTimeout, "users", map[string]any{"error_type": "mine"})
	if got := appErr.Fields["error_type"]; got != "mine" {
		t.Errorf(`Fields["error_type"] = %v, want "mine"`, got)
	}
}

// First match wins, so ordering the classifier list is a real decision.
func TestFirstClassifierWins(t *testing.T) {
	sentinel := errors.New("x")
	spec := adapter.Spec{
		Classify: []adapter.ClassifyFunc{
			adapter.Match(func(error) bool { return true },
				adapter.Classification{Code: errorx.ErrRepoNotFound}),
			adapter.Match(func(error) bool { return true },
				adapter.Classification{Code: errorx.ErrRepoAlreadyExists}),
		},
		Fallback: adapter.Classification{Code: errorx.ErrRepoUnknown},
	}
	if got := spec.Handle(sentinel, "", nil).Type; got != errorx.ErrRepoNotFound {
		t.Errorf("code = %q, want the first classifier's %q", got, errorx.ErrRepoNotFound)
	}
}

// A classifier that claims an error but names no code is an adapter bug. It
// must not produce an AppError with an empty code, which would be untraceable.
func TestClassifierWithoutCodeFallsThrough(t *testing.T) {
	spec := adapter.Spec{
		Classify: []adapter.ClassifyFunc{
			func(error) (adapter.Classification, bool) {
				return adapter.Classification{Message: "no code set"}, true
			},
		},
		Fallback: adapter.Classification{Code: errorx.ErrRepoUnknown},
	}
	got := spec.Handle(errors.New("boom"), "", nil)
	if got.Type != errorx.ErrRepoUnknown {
		t.Errorf("code = %q, want the fallback %q", got.Type, errorx.ErrRepoUnknown)
	}
}
