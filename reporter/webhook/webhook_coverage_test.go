package webhook

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/logger"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
)

// ============================================================================
// SendError — nil Redis
// ============================================================================

func TestSendError_NilRedis(t *testing.T) {
	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, nil, logger.Noop())

	appErr := errorx.New("NIL_REDIS_TEST", "should warn and drop")
	err := reporter.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestSendError_NilRedis_NoLogger(t *testing.T) {
	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, nil, nil)

	appErr := errorx.New("NIL_REDIS_TEST", "should not panic")
	err := reporter.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

// ============================================================================
// doPost — with custom headers
// ============================================================================

func TestDoPost_WithHeaders(t *testing.T) {
	var receivedAuth string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		receivedAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	cfg := WebhookConfig{
		URL:     ts.URL,
		Timeout: 5 * time.Second,
		Headers: map[string]string{
			"Authorization": "Bearer test-token",
		},
	}
	reporter := NewWebhookReporter(cfg, nil, logger.Noop())

	err := reporter.doPost([]byte(`{"test":"headers"}`))
	if err != nil {
		t.Fatalf("doPost returned error: %v", err)
	}
	if receivedAuth != "Bearer test-token" {
		t.Fatalf("expected auth header, got %q", receivedAuth)
	}
}

// ============================================================================
// flush — success path
// ============================================================================

func TestFlusher_Flush_Success(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: ts.URL, Timeout: 5 * time.Second}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())
	flusher := NewWebhookFlusher(reporter, rdb, logger.Noop())

	// Push an entry.
	payload := map[string]any{"code": "FLUSH_TEST", "message": "hello"}
	data, _ := json.Marshal(payload)
	rdb.LPush(context.Background(), redisWebhookPendingKey, data)

	flusher.flush(context.Background())

	// Queue should be drained.
	items, _ := mr.List(redisWebhookPendingKey)
	if len(items) != 0 {
		t.Fatalf("expected 0 items after flush, got %d", len(items))
	}
}

// ============================================================================
// flush — nil rdb
// ============================================================================

func TestFlusher_Flush_NilRDB(t *testing.T) {
	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, nil, logger.Noop())
	flusher := NewWebhookFlusher(reporter, nil, logger.Noop())

	// Should be a no-op.
	flusher.flush(context.Background())
}

// ============================================================================
// flush — doPost fails → re-queue
// ============================================================================

func TestFlusher_Flush_Requeue(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer ts.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: ts.URL, Timeout: 5 * time.Second}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())
	flusher := NewWebhookFlusher(reporter, rdb, logger.Noop())

	payload := map[string]any{"code": "REQUEUE_TEST"}
	data, _ := json.Marshal(payload)
	rdb.LPush(context.Background(), redisWebhookPendingKey, data)

	flusher.flush(context.Background())

	// Item should be re-queued.
	items, _ := mr.List(redisWebhookPendingKey)
	if len(items) != 1 {
		t.Fatalf("expected 1 re-queued item, got %d", len(items))
	}
}

// ============================================================================
// flush — empty queue
// ============================================================================

func TestFlusher_Flush_EmptyQueue(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())
	flusher := NewWebhookFlusher(reporter, rdb, logger.Noop())

	// Should be a no-op.
	flusher.flush(context.Background())
}

// ============================================================================
// run — context cancellation
// ============================================================================

func TestFlusher_Run_ContextCancellation(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())
	flusher := NewWebhookFlusher(reporter, rdb, logger.Noop())

	ctx, cancel := context.WithCancel(context.Background())
	flusher.Start(ctx)

	time.Sleep(50 * time.Millisecond)
	cancel()
	time.Sleep(50 * time.Millisecond) // Give goroutine time to exit.
}

// ============================================================================
// SendError — Redis LPUSH fails
// ============================================================================

func TestSendError_RedisPushFails(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())

	// Close Redis to make LPUSH fail.
	mr.Close()

	appErr := errorx.New("PUSH_FAIL_TEST", "should not panic")
	err := reporter.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil (graceful), got %v", err)
	}
}

func TestSendError_RedisPushFails_NoLogger(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, rdb, nil) // No logger.

	mr.Close()

	appErr := errorx.New("PUSH_FAIL_TEST", "should not panic")
	err := reporter.SendError(appErr)
	if err != nil {
		t.Fatalf("expected nil (graceful), got %v", err)
	}
}

// ============================================================================
// flush — multiple entries, first succeeds, second fails
// ============================================================================

func TestFlusher_Flush_PartialSuccess(t *testing.T) {
	callCount := 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount > 1 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: ts.URL, Timeout: 5 * time.Second}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())
	flusher := NewWebhookFlusher(reporter, rdb, logger.Noop())

	// Push 2 entries.
	for i := 0; i < 2; i++ {
		data, _ := json.Marshal(map[string]any{"idx": i})
		rdb.LPush(context.Background(), redisWebhookPendingKey, data)
	}

	flusher.flush(context.Background())

	// Second entry should be re-queued.
	items, _ := mr.List(redisWebhookPendingKey)
	if len(items) != 1 {
		t.Fatalf("expected 1 re-queued item, got %d", len(items))
	}
}

func TestDoPost_InvalidURL(t *testing.T) {
	cfg := WebhookConfig{URL: "http://invalid\x7furl", Timeout: 1 * time.Second}
	reporter := NewWebhookReporter(cfg, nil, logger.Noop())
	err := reporter.doPost([]byte(`{}`))
	if err == nil {
		t.Fatal("expected error for invalid URL in doPost")
	}
}

func TestSendError_NilRedis_WithLogger(t *testing.T) {
	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, nil, logger.Noop())
	appErr := errorx.New("TEST", "msg")
	_ = reporter.SendError(appErr)
}

func TestSendError_RedisPushFails_WithLogger(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() { _ = rdb.Close() })

	cfg := WebhookConfig{URL: "http://example.com/hook"}
	reporter := NewWebhookReporter(cfg, rdb, logger.Noop())
	mr.Close()

	appErr := errorx.New("PUSH_FAIL_TEST", "msg")
	_ = reporter.SendError(appErr)
}
