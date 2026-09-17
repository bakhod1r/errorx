package asynq

import (
	"errors"
	"testing"

	"github.com/bakhod1r/errorx"
)

func TestHandleError_Nil(t *testing.T) {
	result := HandleError(nil, "task:send_email", nil)
	if result != nil {
		t.Fatalf("expected nil for nil error, got %v", result)
	}
}

func TestHandleError_MarshalError(t *testing.T) {
	err := errors.New("failed to marshal payload")
	result := HandleError(err, "task:send_email", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Type != errorx.ErrExtAsynqPayloadError {
		t.Errorf("expected type %s, got %s", errorx.ErrExtAsynqPayloadError, result.Type)
	}
	if result.Fields["task_type"] != "task:send_email" {
		t.Errorf("expected task_type=task:send_email, got %v", result.Fields["task_type"])
	}
}

func TestHandleError_ConnectionError(t *testing.T) {
	for _, msg := range []string{"connection refused", "dial tcp failed", "unexpected EOF"} {
		t.Run(msg, func(t *testing.T) {
			err := errors.New(msg)
			result := HandleError(err, "", nil)

			if result == nil {
				t.Fatal("expected AppError")
			}
			if result.Type != errorx.ErrExtAsynqConnection {
				t.Errorf("expected type %s, got %s", errorx.ErrExtAsynqConnection, result.Type)
			}
		})
	}
}

func TestHandleError_TimeoutError(t *testing.T) {
	for _, msg := range []string{"operation timeout", "deadline exceeded"} {
		t.Run(msg, func(t *testing.T) {
			err := errors.New(msg)
			result := HandleError(err, "task:process", nil)

			if result == nil {
				t.Fatal("expected AppError")
			}
			if result.Type != errorx.ErrExtAsynqTimeout {
				t.Errorf("expected type %s, got %s", errorx.ErrExtAsynqTimeout, result.Type)
			}
		})
	}
}

func TestHandleError_DefaultError(t *testing.T) {
	err := errors.New("something unknown went wrong")
	result := HandleError(err, "task:cleanup", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Type != errorx.ErrExtAsynqEnqueueFailed {
		t.Errorf("expected type %s, got %s", errorx.ErrExtAsynqEnqueueFailed, result.Type)
	}
}

func TestHandleError_EmptyTaskType(t *testing.T) {
	err := errors.New("something")
	result := HandleError(err, "", nil)

	if result == nil {
		t.Fatal("expected AppError")
	}
	// No task_type field when empty.
	if _, ok := result.Fields["task_type"]; ok {
		t.Error("expected no task_type field when taskType is empty")
	}
}

func TestHandleError_ExtraFields(t *testing.T) {
	err := errors.New("something")
	extra := map[string]any{
		"queue":   "critical",
		"retries": 3,
	}
	result := HandleError(err, "task:x", extra)

	if result == nil {
		t.Fatal("expected AppError")
	}
	if result.Fields["queue"] != "critical" {
		t.Errorf("expected queue=critical, got %v", result.Fields["queue"])
	}
	if result.Fields["retries"] != 3 {
		t.Errorf("expected retries=3, got %v", result.Fields["retries"])
	}
}
