// Package telegram converts Telegram Bot API failures into an errorx.AppError.
package telegram

import (
	"github.com/bakhod1r/errorx"
	"strings"
)

// HandleError converts Telegram API errors to errorx.AppError.
func HandleError(err error, extraFields map[string]any) *errorx.AppError {
	if err == nil {
		return nil
	}

	errMsg := err.Error()
	var appErr *errorx.AppError

	switch {
	case strings.Contains(errMsg, "429") || strings.Contains(errMsg, "Too Many Requests"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtTelegramRateLimit, ""))
	case strings.Contains(errMsg, "timeout") || strings.Contains(errMsg, "deadline"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtTelegramTimeout, ""))
	case strings.Contains(errMsg, "connection") || strings.Contains(errMsg, "dial"):
		appErr = errorx.AutoSource(errorx.New(errorx.ErrExtTelegramConnection, ""))
	default:
		appErr = errorx.AutoSource(errorx.Wrap(err, errorx.ErrExtTelegramAPIError, ""))
	}

	for k, v := range extraFields {
		_ = appErr.WithField(k, v)
	}
	return appErr
}
