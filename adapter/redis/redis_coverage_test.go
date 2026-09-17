package redis

import (
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
)

// ============================================================================
// Empty-key and extra-field branches for each handler
// ============================================================================

func TestHandleRedisError_Auth_EmptyKey(t *testing.T) {
	err := errors.New("WRONGPASS invalid password")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Type != errorx.ErrRepoDatabase {
		t.Errorf("expected %s, got %s", errorx.ErrRepoDatabase, result.Type)
	}
	if result.Fields["error_type"] != "auth" {
		t.Errorf("expected error_type=auth, got %v", result.Fields["error_type"])
	}
}

func TestHandleRedisError_Auth_WithExtraFields(t *testing.T) {
	err := errors.New("WRONGPASS invalid password")
	result := HandleError(err, "key:1", map[string]any{"user": "admin"})

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["user"] != "admin" {
		t.Errorf("expected user=admin, got %v", result.Fields["user"])
	}
}

func TestHandleRedisError_NoScript_EmptyKey(t *testing.T) {
	err := errors.New("NOSCRIPT No matching script")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["error_type"] != "noscript" {
		t.Errorf("expected error_type=noscript, got %v", result.Fields["error_type"])
	}
}

func TestHandleRedisError_NoScript_WithExtra(t *testing.T) {
	err := errors.New("NOSCRIPT No matching script")
	result := HandleError(err, "k", map[string]any{"sha": "abc123"})
	if result.Fields["sha"] != "abc123" {
		t.Errorf("expected sha=abc123")
	}
}

func TestHandleRedisError_NoAuth_EmptyKey(t *testing.T) {
	err := errors.New("NOAUTH Authentication required")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["error_type"] != "noauth" {
		t.Errorf("expected error_type=noauth, got %v", result.Fields["error_type"])
	}
}

func TestHandleRedisError_NoAuth_WithExtra(t *testing.T) {
	err := errors.New("NOAUTH Authentication required")
	result := HandleError(err, "k", map[string]any{"server": "redis-1"})
	if result.Fields["server"] != "redis-1" {
		t.Errorf("expected server=redis-1")
	}
}

func TestHandleRedisError_Timeout_EmptyKey(t *testing.T) {
	err := errors.New("operation timeout")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Type != errorx.ErrRepoTimeout {
		t.Errorf("expected %s, got %s", errorx.ErrRepoTimeout, result.Type)
	}
}

func TestHandleRedisError_Connection_EmptyKey(t *testing.T) {
	err := errors.New("dial tcp: connection refused")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Type != errorx.ErrRepoConnection {
		t.Errorf("expected %s, got %s", errorx.ErrRepoConnection, result.Type)
	}
}

func TestHandleRedisError_Type_EmptyKey(t *testing.T) {
	err := errors.New("WRONGTYPE Operation against a key")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["error_type"] != "wrongtype" {
		t.Errorf("expected error_type=wrongtype")
	}
}

func TestHandleRedisError_Memory_EmptyKey(t *testing.T) {
	err := errors.New("OOM command not allowed")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["error_type"] != "oom" {
		t.Errorf("expected error_type=oom")
	}
}

func TestHandleRedisError_ReadOnly_EmptyKey(t *testing.T) {
	err := errors.New("READONLY You can't write against a read only replica")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["error_type"] != "readonly" {
		t.Errorf("expected error_type=readonly")
	}
}

func TestHandleRedisError_Cluster_EmptyKey(t *testing.T) {
	err := errors.New("CLUSTERDOWN The cluster is down")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["error_type"] != "cluster" {
		t.Errorf("expected error_type=cluster")
	}
}

// ============================================================================
// Extra fields on handlers that already have key coverage
// ============================================================================

func TestHandleRedisError_Connection_WithExtra(t *testing.T) {
	err := errors.New("connection refused")
	result := HandleError(err, "k", map[string]any{"retry": 1})
	if result.Fields["retry"] != 1 {
		t.Errorf("expected retry=1")
	}
}

func TestHandleRedisError_Timeout_WithExtra(t *testing.T) {
	err := errors.New("i/o timeout")
	result := HandleError(err, "k", map[string]any{"op": "GET"})
	if result.Fields["op"] != "GET" {
		t.Errorf("expected op=GET")
	}
}

func TestHandleRedisError_Type_WithExtra(t *testing.T) {
	err := errors.New("WRONGTYPE Op")
	result := HandleError(err, "k", map[string]any{"expected": "string"})
	if result.Fields["expected"] != "string" {
		t.Errorf("expected field")
	}
}

func TestHandleRedisError_Memory_WithExtra(t *testing.T) {
	err := errors.New("OOM")
	result := HandleError(err, "k", map[string]any{"used": "4G"})
	if result.Fields["used"] != "4G" {
		t.Errorf("expected field")
	}
}

func TestHandleRedisError_ReadOnly_WithExtra(t *testing.T) {
	err := errors.New("READONLY replica")
	result := HandleError(err, "k", map[string]any{"node": "slave-1"})
	if result.Fields["node"] != "slave-1" {
		t.Errorf("expected field")
	}
}

func TestHandleRedisError_Cluster_WithExtra(t *testing.T) {
	err := errors.New("CLUSTERDOWN")
	result := HandleError(err, "k", map[string]any{"shard": 3})
	if result.Fields["shard"] != 3 {
		t.Errorf("expected field")
	}
}
