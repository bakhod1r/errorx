package alerter

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	apperrors "github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/logger"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// failingEnqueuer always returns an error.
type failingEnqueuer struct {
	mu    sync.Mutex
	calls int
}

func (f *failingEnqueuer) EnqueueTask(_ context.Context, _ string, _ any, _ ...any) (any, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	return nil, errors.New("enqueue failed")
}

// ============================================================================
// NewAlerter — default config values
// ============================================================================

func TestNewAlerter_Defaults(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{}, nil, nil)
	if a.cfg.MinSeverity != apperrors.SeverityHigh {
		t.Fatalf("expected default MinSeverity HIGH, got %s", a.cfg.MinSeverity)
	}
	if a.cfg.DebouncePeriod != time.Minute {
		t.Fatalf("expected default DebouncePeriod 1m, got %v", a.cfg.DebouncePeriod)
	}
}

// ============================================================================
// SendError — non-AppError
// ============================================================================

func TestSendError_NonAppError(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{MinSeverity: apperrors.SeverityLow}, nil, nil)
	err := a.SendError(errors.New("not an AppError"))
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	enq.mu.Lock()
	defer enq.mu.Unlock()
	if len(enq.tasks) != 0 {
		t.Fatalf("expected 0 tasks, got %d", len(enq.tasks))
	}
}

// ============================================================================
// SendError — enqueue fails, Redis fallback succeeds
// ============================================================================

func TestSendError_EnqueueFails_RedisFallback(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &failingEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	appErr := apperrors.New(apperrors.ErrRepoConnection, "conn error")
	_ = a.SendError(appErr)

	items, _ := mr.List("alerter:pending")
	if len(items) != 1 {
		t.Fatalf("expected 1 pending item, got %d", len(items))
	}
}

// ============================================================================
// SendError — enqueue fails, Redis also unavailable
// ============================================================================

func TestSendError_EnqueueFails_NoRedis(t *testing.T) {
	enq := &failingEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, nil, logger.Noop())

	appErr := apperrors.New(apperrors.ErrRepoConnection, "conn error")
	// Should not panic.
	err := a.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil (graceful), got %v", err)
	}
}

// ============================================================================
// SendError — enqueue fails, Redis LPUSH also fails
// ============================================================================

func TestSendError_EnqueueFails_RedisPushFails(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	// Close Redis to make LPUSH fail.
	mr.Close()

	enq := &failingEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	appErr := apperrors.New(apperrors.ErrRepoConnection, "")
	// Should not panic.
	err := a.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil (graceful), got %v", err)
	}
}

// ============================================================================
// SendError — with details
// ============================================================================

func TestSendError_WithDetails(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, nil, nil)

	appErr := apperrors.New(apperrors.ErrRepoConnection, "conn error").
		WithDetails("extra detail info")
	_ = a.SendError(appErr)

	enq.mu.Lock()
	defer enq.mu.Unlock()
	if len(enq.tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(enq.tasks))
	}
}

// ============================================================================
// Cleanup
// ============================================================================

func TestAlerter_Cleanup(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 1 * time.Millisecond,
	}, nil, nil)

	// Send an error to populate lastSent.
	appErr := apperrors.New(apperrors.ErrRepoConnection, "")
	_ = a.SendError(appErr)

	time.Sleep(10 * time.Millisecond)
	a.Cleanup()

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.lastSent) != 0 {
		t.Fatalf("expected lastSent to be cleaned, got %d entries", len(a.lastSent))
	}
}

// ============================================================================
// StartCleanup
// ============================================================================

func TestAlerter_StartCleanup(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 5 * time.Millisecond,
	}, nil, nil)

	appErr := apperrors.New(apperrors.ErrRepoConnection, "")
	_ = a.SendError(appErr)

	ctx, cancel := context.WithCancel(context.Background())
	a.StartCleanup(ctx)

	time.Sleep(30 * time.Millisecond)
	cancel()

	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.lastSent) != 0 {
		t.Fatalf("expected lastSent to be cleaned by goroutine, got %d", len(a.lastSent))
	}
}

// ============================================================================
// StartPendingLoop — with nil Redis
// ============================================================================

func TestAlerter_StartPendingLoop_NilRedis(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, nil, nil)

	ctx, cancel := context.WithCancel(context.Background())
	// Should return immediately without goroutine.
	a.StartPendingLoop(ctx)
	cancel()
}

// ============================================================================
// StartPendingLoop + flushPending — entries flushed successfully
// ============================================================================

func TestAlerter_FlushPending_Success(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	// Manually push an item into pending.
	payload := AlertPayload{MessageType: "error", Text: "test alert"}
	data, _ := json.Marshal(payload)
	rdb.LPush(context.Background(), "alerter:pending", data)

	// Flush.
	a.flushPending(context.Background())

	enq.mu.Lock()
	defer enq.mu.Unlock()
	if len(enq.tasks) != 1 {
		t.Fatalf("expected 1 task enqueued from flush, got %d", len(enq.tasks))
	}
}

// ============================================================================
// flushPending — re-enqueue on failure
// ============================================================================

func TestAlerter_FlushPending_ReenqueueOnFailure(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &failingEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	payload := AlertPayload{MessageType: "error", Text: "retry me"}
	data, _ := json.Marshal(payload)
	rdb.LPush(context.Background(), "alerter:pending", data)

	a.flushPending(context.Background())

	// Item should be re-queued.
	items, _ := mr.List("alerter:pending")
	if len(items) != 1 {
		t.Fatalf("expected 1 re-queued item, got %d", len(items))
	}
}

// ============================================================================
// flushPending — empty list
// ============================================================================

func TestAlerter_FlushPending_Empty(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	// Should be a no-op.
	a.flushPending(context.Background())

	enq.mu.Lock()
	defer enq.mu.Unlock()
	if len(enq.tasks) != 0 {
		t.Fatalf("expected 0 tasks, got %d", len(enq.tasks))
	}
}

// ============================================================================
// flushPending — invalid JSON in queue
// ============================================================================

func TestAlerter_FlushPending_InvalidJSON(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	// Push invalid JSON.
	rdb.LPush(context.Background(), "alerter:pending", "not-json")
	a.flushPending(context.Background())

	// Invalid JSON is skipped, no tasks enqueued.
	enq.mu.Lock()
	defer enq.mu.Unlock()
	if len(enq.tasks) != 0 {
		t.Fatalf("expected 0 tasks for invalid JSON, got %d", len(enq.tasks))
	}
}

// ============================================================================
// StartPendingLoop — fires and processes
// ============================================================================

func TestAlerter_StartPendingLoop_Fires(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, rdb, logger.Noop())

	payload := AlertPayload{MessageType: "error", Text: "loop test"}
	data, _ := json.Marshal(payload)
	rdb.LPush(context.Background(), "alerter:pending", data)

	ctx, cancel := context.WithCancel(context.Background())
	a.StartPendingLoop(ctx)

	// The ticker in StartPendingLoop is 30s, so manually flush for the test.
	a.flushPending(context.Background())

	enq.mu.Lock()
	count := len(enq.tasks)
	enq.mu.Unlock()

	if count != 1 {
		t.Fatalf("expected 1 task from pending loop, got %d", count)
	}
	cancel()
}

// ============================================================================
// isDebounced — no debounce when period <= 0
// ============================================================================

func TestIsDebounced_NoPeriod(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: -1,
	}, nil, nil)

	if a.isDebounced(apperrors.ErrRepoConnection) {
		t.Fatal("expected no debounce when period <= 0")
	}
}

// ============================================================================
// SendError — enqueue fails, Redis unavailable, no logger
// ============================================================================

func TestSendError_EnqueueFails_NoRedis_NoLogger(t *testing.T) {
	enq := &failingEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 0,
	}, nil, nil) // No Redis, no logger.

	appErr := apperrors.New(apperrors.ErrRepoConnection, "conn error")
	err := a.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestIsDebounced_Expired(t *testing.T) {
	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{
		MinSeverity:    apperrors.SeverityCritical,
		DebouncePeriod: 10 * time.Millisecond,
	}, nil, nil)

	// First call sets lastSent
	if a.isDebounced("TEST_CODE") {
		t.Fatal("first call should not be debounced")
	}
	// Second call immediately is debounced
	if !a.isDebounced("TEST_CODE") {
		t.Fatal("immediate second call should be debounced")
	}
	// Wait for debounce period to expire
	time.Sleep(25 * time.Millisecond)
	// Third call after expiration should not be debounced
	if a.isDebounced("TEST_CODE") {
		t.Fatal("call after expiration should not be debounced")
	}
}

func TestAlerter_StartPendingLoop_Cancel(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	enq := &mockEnqueuer{}
	a := NewAlerter(enq, AlerterConfig{}, rdb, logger.Noop())

	ctx, cancel := context.WithCancel(context.Background())
	a.StartPendingLoop(ctx)
	time.Sleep(20 * time.Millisecond)
	cancel()
	time.Sleep(20 * time.Millisecond)
}
