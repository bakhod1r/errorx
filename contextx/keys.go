// Package contextx carries request-scoped correlation values through context.Context
// using unexported key types so they cannot collide with keys from other packages.
package contextx

import "context"

type ctxKey int

const (
	keyRequestID ctxKey = iota
	keySessionID
	keyUserID
	keyUserRole
	keyIPAddress
	keyUserAgent
	keyAPIVersion
)

func getString(ctx context.Context, k ctxKey) string {
	v, _ := ctx.Value(k).(string)
	return v
}

// WithRequestID returns a copy of ctx carrying the request ID.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, keyRequestID, id)
}

// GetRequestID returns the request ID, or "" when absent.
func GetRequestID(ctx context.Context) string { return getString(ctx, keyRequestID) }

// WithSessionID returns a copy of ctx carrying the session ID.
func WithSessionID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, keySessionID, id)
}

// GetSessionID returns the session ID, or "" when absent.
func GetSessionID(ctx context.Context) string { return getString(ctx, keySessionID) }

// WithUserID returns a copy of ctx carrying the user ID. The value stays untyped
// because identifiers differ per deployment (string, int, uuid).
func WithUserID(ctx context.Context, id any) context.Context {
	return context.WithValue(ctx, keyUserID, id)
}

// GetUserID returns the user ID, or nil when absent.
func GetUserID(ctx context.Context) any { return ctx.Value(keyUserID) }

// WithUserRole returns a copy of ctx carrying the user role.
func WithUserRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, keyUserRole, role)
}

// GetUserRole returns the user role, or "" when absent.
func GetUserRole(ctx context.Context) string { return getString(ctx, keyUserRole) }

// WithIPAddress returns a copy of ctx carrying the client IP address.
func WithIPAddress(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, keyIPAddress, ip)
}

// GetIPAddress returns the client IP address, or "" when absent.
func GetIPAddress(ctx context.Context) string { return getString(ctx, keyIPAddress) }

// WithUserAgent returns a copy of ctx carrying the user agent.
func WithUserAgent(ctx context.Context, ua string) context.Context {
	return context.WithValue(ctx, keyUserAgent, ua)
}

// GetUserAgent returns the user agent, or "" when absent.
func GetUserAgent(ctx context.Context) string { return getString(ctx, keyUserAgent) }

// WithAPIVersion returns a copy of ctx carrying the API version.
func WithAPIVersion(ctx context.Context, v string) context.Context {
	return context.WithValue(ctx, keyAPIVersion, v)
}

// GetAPIVersion returns the API version, or "" when absent.
func GetAPIVersion(ctx context.Context) string { return getString(ctx, keyAPIVersion) }
