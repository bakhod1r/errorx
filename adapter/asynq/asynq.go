// Package asynq converts task-queue failures into an errorx.AppError.
package asynq

import (
	"github.com/bakhod1r/errorx"
	"strings"
)

// HandleError converts Asynq task queue errors to errorx.AppError.
func HandleError(err error, taskType string, extraFields map[string]any) *errorx.AppError {
	if err == nil {
		return nil
	}

	errMsg := err.Error()
	var appErr *errorx.AppError

	switch {
	case strings.Contains(errMsg, "marshal"):
		appErr = errorx.AutoSource(errorx.Wrap(err, errorx.ErrExtAsynqPayloadError, ""))
	case strings.Contains(errMsg, "connection") || strings.Contains(errMsg, "dial") || strings.Contains(errMsg, "EOF"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtAsynqConnection, ""))
	case strings.Contains(errMsg, "timeout") || strings.Contains(errMsg, "deadline"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtAsynqTimeout, ""))
	default:
		appErr = errorx.AutoSource(errorx.Wrap(err, errorx.ErrExtAsynqEnqueueFailed, ""))
	}

	if taskType != "" {
		_ = appErr.WithField("task_type", taskType)
	}
	for k, v := range extraFields {
		_ = appErr.WithField(k, v)
	}
	return appErr
}
