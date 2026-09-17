package logwriter

import (
	"context"
	"errors"
	"testing"
)

func TestLogErrorSimple(t *testing.T) {
	repo := &mockRepository{}
	el := NewErrorLogger(repo, &mockLogger{})

	err := el.LogErrorSimple(context.Background(), "TEST_CODE", "test message", errors.New("inner"))
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if repo.createCallCount != 1 {
		t.Fatalf("expected 1 call, got %d", repo.createCallCount)
	}
	if repo.lastInput.Severity != "ERROR" {
		t.Fatalf("expected severity ERROR, got %s", repo.lastInput.Severity)
	}
}

func TestLogFatal(t *testing.T) {
	repo := &mockRepository{}
	el := NewErrorLogger(repo, &mockLogger{})

	err := el.LogFatal(context.Background(), "FATAL_CODE", "fatal message", errors.New("inner"))
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if repo.lastInput.Severity != "FATAL" {
		t.Fatalf("expected severity FATAL, got %s", repo.lastInput.Severity)
	}
}

func TestLogPanic(t *testing.T) {
	repo := &mockRepository{}
	el := NewErrorLogger(repo, &mockLogger{})

	err := el.LogPanic(context.Background(), "PANIC_CODE", "panic message", errors.New("inner"))
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if repo.lastInput.Severity != "PANIC" {
		t.Fatalf("expected severity PANIC, got %s", repo.lastInput.Severity)
	}
}

func TestLogWarn(t *testing.T) {
	repo := &mockRepository{}
	el := NewErrorLogger(repo, &mockLogger{})

	err := el.LogWarn(context.Background(), "WARN_CODE", "warning message", errors.New("inner"))
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if repo.lastInput.Severity != "WARN" {
		t.Fatalf("expected severity WARN, got %s", repo.lastInput.Severity)
	}
}

func TestLogError_DefaultSeverity(t *testing.T) {
	repo := &mockRepository{}
	el := NewErrorLogger(repo, &mockLogger{})

	err := el.LogError(context.Background(), LogErrorInput{
		Code:    "TEST",
		Message: "test",
	})
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
	if repo.lastInput.Severity != "ERROR" {
		t.Fatalf("expected default severity ERROR, got %s", repo.lastInput.Severity)
	}
}

func TestLogError_RepoFailure(t *testing.T) {
	repo := &mockRepository{err: ErrTestRepoFailure}
	el := NewErrorLogger(repo, &mockLogger{})

	err := el.LogError(context.Background(), LogErrorInput{
		Code:     "TEST",
		Message:  "test",
		Severity: "ERROR",
	})
	if !errors.Is(err, ErrTestRepoFailure) {
		t.Fatalf("expected ErrTestRepoFailure, got %v", err)
	}
}
