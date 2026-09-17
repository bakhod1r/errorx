package logger

import (
	"context"
	"testing"
)

func TestNoop(t *testing.T) {
	l := Noop()
	if l == nil {
		t.Fatal("Noop() returned nil")
	}
}

func TestNoopLogger_AllMethods(t *testing.T) {
	l := Noop()

	// None of these should panic.
	l.Debug("msg")
	l.Debugf("msg %s", "arg")
	l.Debugw("msg", "key", "val")
	l.Info("msg")
	l.Infof("msg %s", "arg")
	l.Infow("msg", "key", "val")
	l.Warn("msg")
	l.Warnf("msg %s", "arg")
	l.Warnw("msg", "key", "val")
	l.Error("msg")
	l.Errorf("msg %s", "arg")
	l.Errorw("msg", "key", "val")
	l.Fatal("msg")
	l.Fatalf("msg %s", "arg")
	l.Fatalw("msg", "key", "val")

	ctx := context.Background()
	l.Debugc(ctx, "msg", "key", "val")
	l.Infoc(ctx, "msg", "key", "val")
	l.Warnc(ctx, "msg", "key", "val")
	l.Errorc(ctx, "msg", "key", "val")
	l.Fatalc(ctx, "msg", "key", "val")
}
