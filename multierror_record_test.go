package errorx_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/contextx"
)

// An aggregate must count as many errors as it holds. Recording it as one
// would make a batch of fifty failures look like a single incident.
func TestRecordGlobalCountsEveryMember(t *testing.T) {
	m := errorx.GetGlobalMetrics()
	m.Reset()
	t.Cleanup(m.Reset)

	errorx.RecordGlobal(context.Background(), errorx.Join(
		errorx.New(errorx.ErrNotFound, "a"),
		errorx.New(errorx.ErrTimeout, "b"),
		errorx.New(errorx.ErrNotFound, "c"),
	))

	stats := m.GetStats()
	if got := stats["total_errors"].(int64); got != 3 {
		t.Errorf("total_errors = %d, want 3", got)
	}

	counts, ok := stats["error_counts"].(map[string]int64)
	if !ok {
		t.Fatal("error_counts has the wrong type")
	}
	if counts[errorx.ErrNotFound] != 2 {
		t.Errorf("count[%s] = %d, want 2", errorx.ErrNotFound, counts[errorx.ErrNotFound])
	}
	if counts[errorx.ErrTimeout] != 1 {
		t.Errorf("count[%s] = %d, want 1", errorx.ErrTimeout, counts[errorx.ErrTimeout])
	}
}

func TestRecordGlobalOnSingleAndNil(t *testing.T) {
	m := errorx.GetGlobalMetrics()
	m.Reset()
	t.Cleanup(m.Reset)

	errorx.RecordGlobal(context.Background(), nil)
	errorx.RecordGlobal(context.Background(), errors.New("not an AppError"))
	if got := m.GetStats()["total_errors"].(int64); got != 0 {
		t.Errorf("total_errors = %d, want 0", got)
	}

	errorx.RecordGlobal(context.Background(), errorx.New(errorx.ErrNotFound, "a"))
	if got := m.GetStats()["total_errors"].(int64); got != 1 {
		t.Errorf("total_errors = %d, want 1", got)
	}
}

func TestChainRecordAllExpandsAggregate(t *testing.T) {
	chain := errorx.NewErrorChain(time.Minute)
	ctx := contextx.WithRequestID(context.Background(), "req-multi")

	chain.RecordAll(ctx, errorx.Join(
		errorx.New(errorx.ErrRepoTimeout, "db"),
		errorx.New(errorx.ErrServiceDependency, "upstream"),
	))

	entries := chain.Get("req-multi")
	if len(entries) != 2 {
		t.Fatalf("len(entries) = %d, want 2", len(entries))
	}
	if entries[0].Code != errorx.ErrRepoTimeout || entries[1].Code != errorx.ErrServiceDependency {
		t.Errorf("entries = %v, want them in join order", entries)
	}
	if entries[0].Layer != string(errorx.LayerRepository) {
		t.Errorf("layer = %q, want %q", entries[0].Layer, errorx.LayerRepository)
	}
}
