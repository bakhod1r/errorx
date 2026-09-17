// Package minio converts MinIO object-storage failures into an errorx.AppError.
package minio

import (
	"errors"
	"github.com/bakhod1r/errorx"
	"github.com/bakhod1r/errorx/adapter"
	"strings"

	"github.com/minio/minio-go/v7"
)

// HandleError handles MinIO errors and converts them to errorx.AppError
// This centralizes all MinIO error handling logic
func HandleError(err error, extraFields map[string]any) *errorx.AppError {
	if err == nil {
		return nil
	}

	var minioErr minio.ErrorResponse
	if errors.As(err, &minioErr) {
		return handleMinioResponseError(minioErr, extraFields)
	}

	return handleMinioGenericError(err, extraFields)
}

func handleMinioResponseError(minioErr minio.ErrorResponse, extraFields map[string]any) *errorx.AppError {
	var appErr *errorx.AppError

	switch minioErr.Code {
	case "NoSuchKey", "NoSuchBucket", "NoSuchUpload", "NoSuchVersion", "ResourceNotFound":
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoNotFound, "minio resource not found"))
	case "AccessDenied":
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoDatabase, "minio access denied"))
	case "EntityTooLarge":
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoDatabase, "minio entity too large"))
	case "BucketAlreadyExists", "BucketAlreadyOwnedByYou":
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoAlreadyExists, "minio bucket already exists"))
	default:
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoDatabase, "minio operation failed"))
	}

	_ = appErr.WithField("minio_code", minioErr.Code)
	// The server message names buckets and object keys, and Details is
	// serialized to clients. It stays in Fields instead.
	_ = appErr.WithField(adapter.DriverErrorField, minioErr.Message)

	for k, value := range extraFields {
		_ = appErr.WithField(k, value)
	}

	return appErr
}

func handleMinioGenericError(err error, extraFields map[string]any) *errorx.AppError {
	errMsg := err.Error()
	var appErr *errorx.AppError

	if strings.Contains(errMsg, "connection") || strings.Contains(errMsg, "dial tcp") {
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoConnection, "minio connection error"))
	} else if strings.Contains(errMsg, "timeout") {
		appErr = errorx.AutoSource(errorx.NewRepoError(errorx.ErrRepoTimeout, "minio operation timeout"))
	} else {
		appErr = errorx.AutoSource(errorx.WrapRepoError(err, errorx.ErrRepoDatabase, "minio operation failed"))
	}

	for k, value := range extraFields {
		_ = appErr.WithField(k, value)
	}
	_ = appErr.WithField(adapter.DriverErrorField, errMsg)

	return appErr
}
