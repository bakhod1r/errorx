package logwriter

import (
	"context"
	"fmt"

	"github.com/bakhod1r/errorx/logger"
)

// ServiceErrorLogger provides service-specific error logging
type ServiceErrorLogger struct {
	errorLogger *ErrorLogger
	logger      logger.Log
	serviceName string
}

// NewServiceErrorLogger creates a new service error logger
func NewServiceErrorLogger(repo Repository, logger logger.Log, serviceName string) *ServiceErrorLogger {
	return &ServiceErrorLogger{
		errorLogger: NewErrorLogger(repo, logger),
		logger:      logger,
		serviceName: serviceName,
	}
}

// LogError logs a service error
func (s *ServiceErrorLogger) LogError(ctx context.Context, code string, message string, err error, metadata map[string]any) error {
	requestID := requestIDFrom(ctx)
	userID := userIDFrom(ctx)

	return s.errorLogger.LogError(ctx, LogErrorInput{
		Code:        code,
		Message:     message,
		Err:         err,
		Severity:    SeverityError,
		ServiceName: s.serviceName,
		RequestID:   requestID,
		UserID:      userID,
		Metadata:    metadata,
	})
}

// LogDatabaseError logs a database error from service
func (s *ServiceErrorLogger) LogDatabaseError(ctx context.Context, err error, operation string, entity string) error {
	return s.LogError(ctx, ErrCodeDatabaseError,
		fmt.Sprintf("Database %s failed for %s", operation, entity),
		err,
		map[string]any{
			"operation": operation,
			"entity":    entity,
		},
	)
}

// LogBusinessError logs a business logic error
func (s *ServiceErrorLogger) LogBusinessError(ctx context.Context, code string, message string, err error, details map[string]any) error {
	return s.LogError(ctx, code, message, err, details)
}
