// Package eventbus converts publish/subscribe failures into an errorx.AppError.
package eventbus

import (
	"github.com/bakhod1r/errorx"
	"strings"
)

// HandleError converts EventBus (Redis Streams) errors to errorx.AppError.
func HandleError(err error, channel string, extraFields map[string]any) *errorx.AppError {
	if err == nil {
		return nil
	}

	errMsg := err.Error()
	var appErr *errorx.AppError

	switch {
	case strings.Contains(errMsg, "connection") || strings.Contains(errMsg, "EOF") || strings.Contains(errMsg, "broken pipe"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtEventBusConnection, ""))
	case strings.Contains(errMsg, "timeout") || strings.Contains(errMsg, "deadline"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtEventBusTimeout, ""))
	default:
		appErr = errorx.AutoSource(errorx.Wrap(err, errorx.ErrExtEventBusPublishFailed, ""))
	}

	if channel != "" {
		_ = appErr.WithField("channel", channel)
	}
	for k, v := range extraFields {
		_ = appErr.WithField(k, v)
	}
	return appErr
}
