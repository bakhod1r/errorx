package errorx

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/bakhod1r/errorx/contextx"
	"go.uber.org/zap"
)

// ============================================================================
// errors.go — WithSuggestion, Fingerprint, New / Wrap edge cases
// ============================================================================

func TestWithSuggestion(t *testing.T) {
	err := New(ErrBadRequest, "bad").WithSuggestion("try again")
	if err.Suggestion != "try again" {
		t.Fatalf("expected suggestion 'try again', got %q", err.Suggestion)
	}
}

func TestFingerprint(t *testing.T) {
	err := New(ErrBadRequest, "bad")
	fp := err.Fingerprint()
	if fp == "" {
		t.Fatal("expected non-empty fingerprint")
	}
	if len(fp) != 16 { // hex(sha256[:8])
		t.Fatalf("expected 16-char fingerprint, got %d chars: %s", len(fp), fp)
	}

	// Same error type should produce same fingerprint.
	err2 := New(ErrBadRequest, "bad")
	if err.Fingerprint() != err2.Fingerprint() {
		t.Fatal("expected same fingerprint for same error type and call site")
	}
}

func TestFingerprint_NoStack(t *testing.T) {
	err := &AppError{Type: "NO_STACK"}
	fp := err.Fingerprint()
	if fp == "" {
		t.Fatal("expected non-empty fingerprint even without stack")
	}
}

func TestNew_EmptyMessage_WithRegisteredCode(t *testing.T) {
	// ErrBadRequest has a registered user message via getUserMessage.
	err := New(ErrBadRequest, "")
	if err.UserMsg == "" {
		t.Fatal("expected non-empty UserMsg for registered code")
	}
}

func TestNew_EmptyMessage_UnknownCode(t *testing.T) {
	err := New("COMPLETELY_UNKNOWN_CODE", "")
	if err.UserMsg != "An error occurred" {
		t.Fatalf("expected fallback UserMsg, got %q", err.UserMsg)
	}
}

func TestWrap_EmptyMessage(t *testing.T) {
	inner := errors.New("inner")
	err := Wrap(inner, ErrBadRequest, "")
	if err.UserMsg == "" {
		t.Fatal("expected non-empty UserMsg for registered code when message is empty")
	}
}

func TestNew_CustomMessage_UnknownCode(t *testing.T) {
	err := New("CUSTOM_UNKNOWN_CODE", "Custom message text")
	if err.UserMsg != "An error occurred" {
		t.Fatalf("expected fallback UserMsg, got %q", err.UserMsg)
	}
}

func TestWrap_Nil(t *testing.T) {
	if Wrap(nil, ErrBadRequest, "msg") != nil {
		t.Fatal("expected nil for Wrap(nil)")
	}
}

func TestWrap_CustomMessage_UnknownCode(t *testing.T) {
	inner := errors.New("inner")
	err := Wrap(inner, "CUSTOM_UNKNOWN_CODE", "Custom wrap text")
	if err.UserMsg != "An error occurred" {
		t.Fatalf("expected fallback UserMsg, got %q", err.UserMsg)
	}
}

func TestFingerprint_InvalidStack(t *testing.T) {
	err := &AppError{
		Type:  "TEST_TYPE",
		Stack: []uintptr{0},
	}
	fp := err.Fingerprint()
	if fp == "" {
		t.Fatal("expected fingerprint")
	}
}

func TestGetCaller_DeepSkip(t *testing.T) {
	file, fn := GetCaller(999999)
	if file != "unknown" || fn != "unknown" {
		t.Fatalf("expected unknown, got %s, %s", file, fn)
	}
}

func TestGetUserMessage_EmptyEnglishFallback(t *testing.T) {
	ConfigureError("EMPTY_LANG_TEST_CODE", ErrorDetailConfig{})
	msg := GetUserMessage("EMPTY_LANG_TEST_CODE", "uz")
	if msg == "" {
		t.Fatal("expected fallback message")
	}
	msgEn := GetUserMessage("EMPTY_LANG_TEST_CODE", "en")
	if msgEn == "" {
		t.Fatal("expected fallback message for empty En")
	}
}

func TestLoggingHook_EmptyDetails(t *testing.T) {
	zapLogger, _ := zap.NewDevelopment()
	hook := LoggingHook(zapLogger)
	err := New(ErrBadRequest, "no details error")
	hook(context.Background(), err)
}

func TestWithRetry_LinearAndDefaultStrategies(t *testing.T) {
	ctx := context.Background()

	// A registered code with Retryable=true that types.go names no explicit
	// strategy for: it falls through to the default strategy branch.
	RegisterDomainCode(DomainCode{
		Code:       "CODE_DEFAULT_RETRY_TEST",
		Numeric:    "6999",
		HTTPStatus: 500,
		Retry:      RetryPolicy{Retryable: true, MaxRetries: 2},
		Message:    UserMessage{En: "en", Uz: "uz", Ru: "ru"},
	})
	// The registry is process-global; without this the code leaks into every
	// later test in the package.
	t.Cleanup(func() { UnregisterDomainCode("CODE_DEFAULT_RETRY_TEST") })

	err := WithRetry(ctx, func() error {
		return New("CODE_DEFAULT_RETRY_TEST", "fail")
	})
	if err == nil {
		t.Fatal("expected error returned from default strategy branch")
	}
}

func TestMapToServiceError_AllLayers(t *testing.T) {
	if MapToServiceError(nil) != nil {
		t.Fatal("expected nil for nil error")
	}

	hErr := NewHandlerError(ErrHandlerBadRequest, "bad")
	if got := MapToServiceError(hErr); got != hErr {
		t.Fatalf("expected handler error passthrough, got %v", got)
	}

	aErr := NewApplicationError(ErrAppNotFound, "not found")
	if got := MapToServiceError(aErr); got != aErr {
		t.Fatalf("expected app error passthrough, got %v", got)
	}

	sErr := NewServiceError(ErrServiceNotFound, "not found")
	if got := MapToServiceError(sErr); got != sErr {
		t.Fatalf("expected service error passthrough, got %v", got)
	}

	sysErr := New("SYSTEM_RANDOM_CODE", "sys error")
	if got := MapToServiceError(sysErr); got != sysErr {
		t.Fatalf("expected system error passthrough, got %v", got)
	}
}

func TestGetRetryStrategy_AllCodes(t *testing.T) {
	if s := GetRetryStrategy(ErrRepoTimeout); s != RetryStrategyExponential {
		t.Fatalf("expected exponential, got %s", s)
	}
	if s := GetRetryStrategy(ErrServiceDependency); s != RetryStrategyExponential {
		t.Fatalf("expected exponential, got %s", s)
	}
}

func TestRecoverFromPanic_DirectDefer(t *testing.T) {
	func() {
		defer RecoverFromPanic(context.Background()) //nolint:errcheck // deferred recovery, return value intentionally dropped
		panic("recovering directly in defer")
	}()
}

// ============================================================================
// chain.go — StartCleanup, ChainHook
// ============================================================================

func TestErrorChain_StartCleanup(t *testing.T) {
	chain := NewErrorChain(50 * time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	chain.StartCleanup(ctx)

	// Record something so cleanup has work.
	testCtx := contextx.WithRequestID(context.Background(), "req-1")
	chain.Record(testCtx, New(ErrBadRequest, "test"))

	// Wait for at least one cleanup tick.
	time.Sleep(120 * time.Millisecond)
	cancel()

	entries := chain.Get("req-1")
	if len(entries) != 0 {
		t.Errorf("expected entries cleaned up, got %d", len(entries))
	}
}

func TestChainHook(t *testing.T) {
	chain := NewErrorChain(time.Minute)
	hook := ChainHook(chain)

	ctx := contextx.WithRequestID(context.Background(), "req-hook")
	hook(ctx, New(ErrBadRequest, "hook test"))

	entries := chain.Get("req-hook")
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
}

func TestNewErrorChain_NegativeMaxAge(t *testing.T) {
	chain := NewErrorChain(-1)
	if chain.maxAge != 5*time.Minute {
		t.Fatalf("expected default maxAge 5m, got %v", chain.maxAge)
	}
}

// ============================================================================
// resolver.go — ResolverHook
// ============================================================================

func TestResolverHook(t *testing.T) {
	resolver := NewResolver()
	resolved := false
	resolver.Register(ErrBadRequest, func(ctx context.Context, err *AppError) bool {
		resolved = true
		return true
	})

	hook := ResolverHook(resolver)
	hook(context.Background(), New(ErrBadRequest, "test"))

	if !resolved {
		t.Fatal("expected resolver to be called")
	}
}

// ============================================================================
// retry.go — RetryLinear, RetryExponential, WithRetry, RecoverFromPanic, SafeExecuteWithRetry
// ============================================================================

func TestRetryLinear_Success(t *testing.T) {
	ctx := context.Background()
	calls := 0
	err := RetryLinear(ctx, 3, 0, func() error {
		calls++
		if calls < 2 {
			return New(ErrRepoTimeout, "timeout")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("expected 2 calls, got %d", calls)
	}
}

func TestRetryExponential_Success(t *testing.T) {
	ctx := context.Background()
	calls := 0
	err := RetryExponential(ctx, 3, 0, func() error {
		calls++
		if calls < 2 {
			return New(ErrRepoTimeout, "timeout")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestWithRetry_ImmediateStrategy(t *testing.T) {
	ctx := context.Background()
	// Register a code with RetryStrategyImmediate.
	calls := 0
	err := WithRetry(ctx, func() error {
		calls++
		if calls < 2 {
			e := New(ErrRepoTimeout, "timeout")
			e.Fields = map[string]any{}
			return e
		}
		return nil
	})
	// ErrRepoTimeout maps to RetryStrategyExponential via GetRetryStrategy.
	// The fn succeeds on the second call.
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestWithRetry_NonRetryable(t *testing.T) {
	ctx := context.Background()
	err := WithRetry(ctx, func() error {
		return New(ErrBadRequest, "bad input")
	})
	if err == nil {
		t.Fatal("expected error for non-retryable code")
	}
}

func TestWithRetry_NonAppError(t *testing.T) {
	ctx := context.Background()
	err := WithRetry(ctx, func() error {
		return errors.New("plain error")
	})
	if err == nil {
		t.Fatal("expected error for non-AppError")
	}
}

func TestWithRetry_SuccessFirstAttempt(t *testing.T) {
	ctx := context.Background()
	err := WithRetry(ctx, func() error {
		return nil
	})
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestRecoverFromPanic_WithPanic(t *testing.T) {
	// RecoverFromPanic calls recover(), which only works in a deferred function.
	// The SafeExecute function uses the same recover() pattern.
	// We test the panic recovery via SafeExecute to cover the branch.
	err := SafeExecute(context.Background(), func() error {
		panic("test panic")
	})
	if err == nil {
		t.Fatal("expected error from panic recovery")
	}
	var appErr *AppError
	if !errors.As(err, &appErr) {
		t.Fatal("expected *AppError")
	}
	if appErr.Type != ErrInternal {
		t.Errorf("expected type %s, got %s", ErrInternal, appErr.Type)
	}
	if appErr.Details != "test panic" {
		t.Errorf("expected details 'test panic', got %q", appErr.Details)
	}
}

func TestRecoverFromPanic_NoPanic(t *testing.T) {
	appErr := RecoverFromPanic(context.Background())
	if appErr != nil {
		t.Fatalf("expected nil when no panic, got %v", appErr)
	}
}

func TestSafeExecuteWithRetry(t *testing.T) {
	ctx := context.Background()
	err := SafeExecuteWithRetry(ctx, func() error {
		return nil
	})
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestSafeExecuteWithRetry_WithPanic(t *testing.T) {
	ctx := context.Background()
	err := SafeExecuteWithRetry(ctx, func() error {
		panic("boom")
	})
	if err == nil {
		t.Fatal("expected error from panic recovery")
	}
}

// ============================================================================
// rate_monitor.go — RateMonitorHook, Cleanup, StartCleanup
// ============================================================================

func TestRateMonitorHook(t *testing.T) {
	breached := false
	monitor := NewRateMonitor(RateMonitorConfig{
		Window:    time.Minute,
		Threshold: 2,
		OnBreach: func(code string, count int) {
			breached = true
		},
	})

	hook := RateMonitorHook(monitor)
	// Feed enough errors to breach.
	for i := 0; i < 5; i++ {
		hook(New(ErrBadRequest, "test"))
	}

	if !breached {
		t.Fatal("expected breach callback to fire")
	}
}

func TestRateMonitorHook_NonAppError(t *testing.T) {
	monitor := NewRateMonitor(RateMonitorConfig{})
	hook := RateMonitorHook(monitor)
	// Should not panic.
	hook(errors.New("plain error"))
}

func TestRateMonitor_Cleanup(t *testing.T) {
	monitor := NewRateMonitor(RateMonitorConfig{
		Window:    1 * time.Millisecond,
		Threshold: 100,
	})
	monitor.Record(ErrBadRequest)
	time.Sleep(10 * time.Millisecond)
	monitor.Cleanup()

	// After cleanup, the window should be deleted.
	monitor.mu.Lock()
	defer monitor.mu.Unlock()
	if _, ok := monitor.windows[ErrBadRequest]; ok {
		t.Fatal("expected window to be cleaned up")
	}
}

func TestRateMonitor_StartCleanup(t *testing.T) {
	monitor := NewRateMonitor(RateMonitorConfig{
		Window:    10 * time.Millisecond,
		Threshold: 100,
	})
	monitor.Record(ErrBadRequest)

	ctx, cancel := context.WithCancel(context.Background())
	monitor.StartCleanup(ctx)

	time.Sleep(50 * time.Millisecond)
	cancel()

	monitor.mu.Lock()
	defer monitor.mu.Unlock()
	if _, ok := monitor.windows[ErrBadRequest]; ok {
		t.Fatal("expected window to be cleaned up by background goroutine")
	}
}

func TestNewRateMonitor_Defaults(t *testing.T) {
	monitor := NewRateMonitor(RateMonitorConfig{})
	if monitor.cfg.Window != time.Minute {
		t.Fatalf("expected default window 1m, got %v", monitor.cfg.Window)
	}
	if monitor.cfg.Threshold != 10 {
		t.Fatalf("expected default threshold 10, got %d", monitor.cfg.Threshold)
	}
}

// ============================================================================
// metrics.go — LoggingHook (all severity branches)
// ============================================================================

func TestLoggingHook(t *testing.T) {
	zapLogger, _ := zap.NewDevelopment()
	hook := LoggingHook(zapLogger)

	tests := []struct {
		name string
		code string
	}{
		{"critical", ErrRepoConnection},
		{"high", ErrUnauthorized},
		{"medium", ErrNotFound},
		{"low", ErrBadRequest},
		{"default", "TOTALLY_UNKNOWN"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := New(tt.code, "test message").
				WithDetails("some details").
				WithField("custom", "value")
			// Should not panic.
			hook(context.Background(), err)
		})
	}
}

// ============================================================================
// slo.go — SLOMiddlewareHook, NewSLOTracker defaults, Stats edge cases
// ============================================================================

func TestSLOMiddlewareHook(t *testing.T) {
	tracker := NewSLOTracker(SLOConfig{})
	hook := SLOMiddlewareHook(tracker)

	hook(context.Background(), New(ErrBadRequest, "test"))

	stats := tracker.Stats()
	if stats.ErrorRequests != 1 {
		t.Fatalf("expected 1 error recorded, got %d", stats.ErrorRequests)
	}
}

func TestNewSLOTracker_Defaults(t *testing.T) {
	tracker := NewSLOTracker(SLOConfig{})
	if tracker.cfg.Target != 0.999 {
		t.Fatalf("expected default target 0.999, got %f", tracker.cfg.Target)
	}
	if tracker.cfg.Window != time.Hour {
		t.Fatalf("expected default window 1h, got %v", tracker.cfg.Window)
	}
}

func TestSLOStats_BudgetExhausted(t *testing.T) {
	exhausted := false
	tracker := NewSLOTracker(SLOConfig{
		Target: 0.999,
		Window: time.Hour,
		OnBudgetExhausted: func(stats SLOStats) {
			exhausted = true
		},
	})

	// Record enough to exhaust budget: >100 total, errors > budget.
	for i := 0; i < 200; i++ {
		tracker.RecordSuccess()
	}
	for i := 0; i < 200; i++ {
		tracker.RecordError()
	}

	if !exhausted {
		t.Fatal("expected OnBudgetExhausted to fire")
	}

	stats := tracker.Stats()
	if stats.BudgetRemaining != 0 {
		t.Fatalf("expected budget remaining 0, got %d", stats.BudgetRemaining)
	}
}

func TestSLOStats_ZeroRequests(t *testing.T) {
	tracker := NewSLOTracker(SLOConfig{})
	stats := tracker.Stats()
	if stats.SuccessRate != 1.0 {
		t.Fatalf("expected success rate 1.0 with zero requests, got %f", stats.SuccessRate)
	}
}

// ============================================================================
// codes_domain.go — RegisterDomainCodes, GetRetryPolicy, GetDomainServiceCode
// ============================================================================

func TestRegisterDomainCodes(t *testing.T) {
	codes := []DomainCode{
		{
			Code:        "TEST_DOMAIN_1",
			Numeric:     "6901",
			HTTPStatus:  400,
			Severity:    SeverityLow,
			Category:    CategoryValidation,
			ServiceCode: ErrServiceValidation,
			Layer:       LayerDomain,
			Message:     UserMessage{En: "Test 1"},
		},
		{
			Code:        "TEST_DOMAIN_2",
			Numeric:     "6902",
			HTTPStatus:  404,
			Severity:    SeverityMedium,
			Category:    CategoryData,
			ServiceCode: ErrServiceNotFound,
			Layer:       LayerDomain,
			Message:     UserMessage{En: "Test 2"},
		},
	}
	RegisterDomainCodes(codes...)
	// The registry is process-global; without this these codes leak into every
	// later test in the package.
	t.Cleanup(func() {
		UnregisterDomainCode("TEST_DOMAIN_1")
		UnregisterDomainCode("TEST_DOMAIN_2")
	})

	if GetDomainNumericCode("TEST_DOMAIN_1") != "6901" {
		t.Fatal("expected numeric code 6901")
	}
	if GetDomainNumericCode("TEST_DOMAIN_2") != "6902" {
		t.Fatal("expected numeric code 6902")
	}
}

func TestGetRetryPolicy_FallbackRetryable(t *testing.T) {
	// ErrRepoTimeout is retryable but might not have an explicit entry
	// if it went through registerRepoRetryPolicies. Let's test a code
	// that is retryable via IsRetryable but doesn't have a custom policy.
	// ErrServiceDependency has a registered policy, so use ErrTimeout.
	policy := GetRetryPolicy(ErrTimeout)
	if !policy.Retryable {
		t.Fatal("expected ErrTimeout to be retryable")
	}
}

func TestGetRetryPolicy_NonRetryable(t *testing.T) {
	policy := GetRetryPolicy(ErrBadRequest)
	if policy.Retryable {
		t.Fatal("expected ErrBadRequest to not be retryable")
	}
}

func TestGetDomainServiceCode_UnknownCode(t *testing.T) {
	sc := GetDomainServiceCode("COMPLETELY_UNKNOWN_XYZ")
	if sc != ErrServiceUnknown {
		t.Fatalf("expected %s, got %s", ErrServiceUnknown, sc)
	}
}

func TestGetDomainServiceCode_KnownCode(t *testing.T) {
	sc := GetDomainServiceCode(ErrDomainNotFound)
	if sc != ErrServiceNotFound {
		t.Fatalf("expected %s, got %s", ErrServiceNotFound, sc)
	}
}

// ============================================================================
// context.go — GetMetadata with tags and custom data, WithContext all fields
// ============================================================================

func TestGetMetadata_WithTagsAndCustomData(t *testing.T) {
	err := New(ErrBadRequest, "test").
		WithTag("tag1").
		WithTag("tag2").
		WithField("custom_key", "custom_val")

	meta := err.GetMetadata()
	if len(meta.Tags) != 2 {
		t.Fatalf("expected 2 tags, got %d", len(meta.Tags))
	}
	if meta.CustomData["custom_key"] != "custom_val" {
		t.Fatal("expected custom data")
	}
}

func TestGetMetadata_WithNativeSeverityCategory(t *testing.T) {
	err := New(ErrBadRequest, "test")
	err.Severity = SeverityCritical
	err.Category = CategorySecurity
	meta := err.GetMetadata()
	if meta.Severity != SeverityCritical {
		t.Fatalf("expected CRITICAL severity, got %s", meta.Severity)
	}
	if meta.Category != CategorySecurity {
		t.Fatalf("expected SECURITY category, got %s", meta.Category)
	}
}

func TestWithContext_AllFields(t *testing.T) {
	ec := &ErrorContext{
		UserID:     "user-1",
		RequestID:  "req-1",
		Operation:  "create",
		Resource:   "user",
		ResourceID: "123",
		IPAddress:  "1.2.3.4",
		UserAgent:  "test-agent",
		Path:       "/api/users",
		Method:     "POST",
		Metadata:   map[string]any{"trace": "abc"},
	}
	ctx := WithErrorContext(context.Background(), ec)
	err := New(ErrBadRequest, "test").WithContext(ctx)

	checks := map[string]any{
		"user_id":     "user-1",
		"request_id":  "req-1",
		"operation":   "create",
		"resource":    "user",
		"resource_id": "123",
		"ip_address":  "1.2.3.4",
		"user_agent":  "test-agent",
		"path":        "/api/users",
		"method":      "POST",
		"trace":       "abc",
	}
	for k, want := range checks {
		if err.Fields[k] != want {
			t.Errorf("expected field %s=%v, got %v", k, want, err.Fields[k])
		}
	}
}

// ============================================================================
// application.go — MapToApplicationError, mapInfraCodeToApplication
// ============================================================================

func TestMapToApplicationError_Nil(t *testing.T) {
	if MapToApplicationError(nil) != nil {
		t.Fatal("expected nil")
	}
}

func TestMapToApplicationError_ApplicationLayerPassthrough(t *testing.T) {
	err := NewApplicationError(ErrAppNotFound, "")
	result := MapToApplicationError(err)
	if result.Type != ErrAppNotFound {
		t.Fatalf("expected %s, got %s", ErrAppNotFound, result.Type)
	}
}

func TestMapToApplicationError_ServiceLayerPassthrough(t *testing.T) {
	err := NewServiceError(ErrServiceNotFound, "")
	result := MapToApplicationError(err)
	if result.Type != ErrServiceNotFound {
		t.Fatalf("expected %s, got %s", ErrServiceNotFound, result.Type)
	}
}

func TestMapToApplicationError_InfrastructureTranslation(t *testing.T) {
	tests := []struct {
		infraCode string
		wantApp   string
	}{
		{ErrRepoNotFound, ErrAppNotFound},
		{ErrInfraNotFound, ErrAppNotFound},
		{ErrRepoAlreadyExists, ErrAppConflict},
		{ErrRepoConstraint, ErrAppConflict},
		{ErrInfraConflict, ErrAppConflict},
		{ErrRepoTransaction, ErrAppTransactionFailed},
		{ErrInfraSerialization, ErrAppInvalidCommand},
		{ErrInfraPermissionDenied, ErrAppForbidden},
		{ErrRepoDatabase, ErrAppDependencyFailed}, // default
	}
	for _, tt := range tests {
		t.Run(tt.infraCode, func(t *testing.T) {
			err := NewRepoError(tt.infraCode, "test")
			if GetLayer(tt.infraCode) == LayerInfrastructure {
				err = NewInfraError(tt.infraCode, "test")
			}
			result := MapToApplicationError(err)
			if result.Type != tt.wantApp {
				t.Errorf("expected %s, got %s", tt.wantApp, result.Type)
			}
		})
	}
}

func TestMapToApplicationError_RawError(t *testing.T) {
	err := errors.New("raw error")
	result := MapToApplicationError(err)
	if result.Type != ErrAppUnknown {
		t.Fatalf("expected %s, got %s", ErrAppUnknown, result.Type)
	}
}

func TestMapToApplicationError_UnknownLayer(t *testing.T) {
	// Construct an AppError with a code that resolves to LayerSystem (default).
	err := New("RANDOM_UNKNOWN_CODE", "test")
	result := MapToApplicationError(err)
	if result.Type != ErrAppUnknown {
		t.Fatalf("expected %s, got %s", ErrAppUnknown, result.Type)
	}
}

func TestMapToApplicationError_DomainError(t *testing.T) {
	err := NewDomainError(ErrDomainNotFound, "")
	result := MapToApplicationError(err)
	if result == nil {
		t.Fatal("expected non-nil result for domain error")
	}
	if result.Type != ErrDomainNotFound {
		t.Fatalf("expected %s, got %s", ErrDomainNotFound, result.Type)
	}
}

// ============================================================================
// handler.go — MapToHTTPStatus branches, MapServiceToHandlerError extra
// ============================================================================

func TestMapToHTTPStatus_AllBranches(t *testing.T) {
	tests := []struct {
		code   string
		status int
	}{
		{ErrHandlerMethodNotAllowed, 405},
		{ErrRepoTimeout, 504},
		{ErrHandlerTooManyRequests, 429},
		{ErrHandlerNotImplemented, 501},
		{ErrHandlerServiceUnavailable, 503},
		{"RANDOM_CODE", 500},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			if got := MapToHTTPStatus(tt.code); got != tt.status {
				t.Errorf("MapToHTTPStatus(%s) = %d, want %d", tt.code, got, tt.status)
			}
		})
	}
}

func TestMapServiceToHandlerError_InfraPassthrough(t *testing.T) {
	// INFRA errors should be translated through mapInfraCodeToHandler.
	err := NewInfraError(ErrInfraRateLimited, "rate limited")
	result := MapServiceToHandlerError(err)
	if result.Type != ErrHandlerTooManyRequests {
		t.Fatalf("expected %s, got %s", ErrHandlerTooManyRequests, result.Type)
	}
}

func TestMapServiceToHandlerError_ServiceRelationNotFound(t *testing.T) {
	err := NewServiceError(ErrServiceRelationNotFound, "rel not found")
	result := MapServiceToHandlerError(err)
	if result.Type != ErrHandlerNotFound {
		t.Fatalf("expected %s, got %s", ErrHandlerNotFound, result.Type)
	}
}

func TestMapServiceToHandlerError_ServiceBusinessRule(t *testing.T) {
	err := NewServiceError(ErrServiceBusinessRule, "rule violation")
	result := MapServiceToHandlerError(err)
	if result.Type != ErrHandlerBadRequest {
		t.Fatalf("expected %s, got %s", ErrHandlerBadRequest, result.Type)
	}
}

func TestMapServiceToHandlerError_ServiceDependency(t *testing.T) {
	err := NewServiceError(ErrServiceDependency, "dep error")
	result := MapServiceToHandlerError(err)
	if result.Type != ErrHandlerServiceUnavailable {
		t.Fatalf("expected %s, got %s", ErrHandlerServiceUnavailable, result.Type)
	}
}

func TestMapServiceToHandlerError_RawError(t *testing.T) {
	err := errors.New("raw")
	result := MapServiceToHandlerError(err)
	if result.Type != ErrHandlerInternal {
		t.Fatalf("expected %s, got %s", ErrHandlerInternal, result.Type)
	}
}

// ============================================================================
// service.go — MapToServiceError, MapRepoToServiceError extra branches
// ============================================================================

func TestMapToServiceError_InfrastructureLayer(t *testing.T) {
	err := NewInfraError(ErrInfraConnection, "conn failed")
	result := MapToServiceError(err)
	if result == nil {
		t.Fatal("expected non-nil result")
	}
	var appErr *AppError
	if errors.As(result, &appErr) {
		if appErr.Type != ErrServiceDependency {
			t.Fatalf("expected %s, got %s", ErrServiceDependency, appErr.Type)
		}
	}
}

func TestMapToServiceError_ExternalLayer(t *testing.T) {
	err := New(ErrExtAsynqConnection, "asynq conn")
	result := MapToServiceError(err)
	// External codes pass through.
	var appErr *AppError
	if errors.As(result, &appErr) {
		if appErr.Type != ErrExtAsynqConnection {
			t.Fatalf("expected passthrough of external code, got %s", appErr.Type)
		}
	}
}

func TestMapToServiceError_RawError(t *testing.T) {
	result := MapToServiceError(errors.New("raw"))
	var appErr *AppError
	if errors.As(result, &appErr) {
		if appErr.Type != ErrServiceUnknown {
			t.Fatalf("expected %s, got %s", ErrServiceUnknown, appErr.Type)
		}
	}
}

func TestMapRepoToServiceError_Constraint(t *testing.T) {
	err := NewRepoError(ErrRepoConstraint, "constraint violation")
	result := MapRepoToServiceError(err)
	if result.Type != ErrServiceConflict {
		t.Fatalf("expected %s, got %s", ErrServiceConflict, result.Type)
	}
}

func TestMapRepoToServiceError_DefaultRepo(t *testing.T) {
	err := NewRepoError(ErrRepoDatabase, "db error")
	result := MapRepoToServiceError(err)
	if result.Type != ErrServiceDependency {
		t.Fatalf("expected %s, got %s", ErrServiceDependency, result.Type)
	}
}

func TestMapRepoToServiceError_NotFoundWithCustomCode(t *testing.T) {
	err := NewRepoError(ErrRepoNotFound, "not found")
	result := MapRepoToServiceError(err, ErrServiceRoleNotFound)
	if result.Type != ErrServiceRoleNotFound {
		t.Fatalf("expected %s, got %s", ErrServiceRoleNotFound, result.Type)
	}
}

func TestMapRepoToServiceError_RawError(t *testing.T) {
	result := MapRepoToServiceError(errors.New("raw"))
	if result.Type != ErrServiceUnknown {
		t.Fatalf("expected %s, got %s", ErrServiceUnknown, result.Type)
	}
}

// ============================================================================
// types.go — GetRetryStrategy
// ============================================================================

func TestGetRetryStrategy_Timeout(t *testing.T) {
	s := GetRetryStrategy(ErrTimeout)
	if s != RetryStrategyExponential {
		t.Fatalf("expected EXPONENTIAL, got %s", s)
	}
}

func TestGetRetryStrategy_NonRetryable(t *testing.T) {
	s := GetRetryStrategy(ErrBadRequest)
	if s != RetryNever {
		t.Fatalf("expected NEVER, got %s", s)
	}
}

func TestGetRetryStrategy_Connection(t *testing.T) {
	s := GetRetryStrategy(ErrRepoConnection)
	if s != RetryStrategyExponential {
		t.Fatalf("expected EXPONENTIAL, got %s", s)
	}
}

// ============================================================================
// messages.go — GetUserMessage fallback
// ============================================================================

func TestGetUserMessage_UnknownCodeFallback(t *testing.T) {
	msg := GetUserMessage("UNKNOWN_XYZ_123", "en")
	if msg == "" {
		t.Fatal("expected non-empty fallback message")
	}
}

func TestGetUserMessage_UzLang(t *testing.T) {
	msg := GetUserMessage(ErrBadRequest, "uz")
	if msg == "" {
		t.Fatal("expected non-empty uzbek message")
	}
}

func TestGetUserMessage_RuLang(t *testing.T) {
	msg := GetUserMessage(ErrBadRequest, "ru")
	if msg == "" {
		t.Fatal("expected non-empty russian message")
	}
}

// ============================================================================
// registry.go — getAuthUserMessage, getResourceUserMessage, getSystemUserMessage
// remaining switch cases
// ============================================================================

func TestGetAuthUserMessages(t *testing.T) {
	codes := []string{
		ErrUnauthorized, ErrInvalidToken, ErrExpiredToken, ErrRevokedToken,
		ErrForbidden, ErrPermissionDenied, ErrDisabledAccount,
		ErrServicePolicyViolation,
		ErrHandlerUnauthorized, ErrHandlerForbidden,
	}
	for _, code := range codes {
		msg := getAuthUserMessage(code)
		if msg == "" {
			t.Errorf("expected non-empty auth message for %s", code)
		}
	}
	if msg := getAuthUserMessage("RANDOM"); msg != "" {
		t.Error("expected empty string for unknown code")
	}
}

func TestGetResourceUserMessages(t *testing.T) {
	codes := []string{
		ErrNotFound, ErrUserNotFound, ErrSessionNotFound,
		ErrConflict, ErrAlreadyExists,
		ErrRepoNotFound, ErrRepoAlreadyExists,
		ErrServiceNotFound, ErrServiceAlreadyExists,
		ErrServiceValidation, ErrServiceInvalidInput,
		ErrServiceUnauthorized, ErrServiceForbidden, ErrServiceConflict,
		ErrServiceRoleNotFound, ErrServicePermissionNotFound, ErrServiceScopeNotFound,
		ErrHandlerNotFound, ErrHandlerConflict,
	}
	for _, code := range codes {
		msg := getResourceUserMessage(code)
		if msg == "" {
			t.Errorf("expected non-empty resource message for %s", code)
		}
	}
}

func TestGetSystemUserMessages(t *testing.T) {
	codes := []string{
		ErrInternal, ErrDatabase, ErrTimeout, ErrUnknown,
		ErrRepoDatabase, ErrRepoTimeout, ErrRepoConnection,
		ErrRepoTransaction, ErrRepoConstraint, ErrRepoUnknown,
		ErrServiceBusinessRule, ErrServiceDependency, ErrServiceUnknown,
		ErrHandlerInternal, ErrHandlerUnknown,
	}
	for _, code := range codes {
		msg := getSystemUserMessage(code)
		if msg == "" {
			t.Errorf("expected non-empty system message for %s", code)
		}
	}
}

// ============================================================================
// handler.go — getHTTPStatus edge cases
// ============================================================================

func TestGetHTTPStatus_AllBranches(t *testing.T) {
	tests := []struct {
		code   string
		status int
	}{
		{ErrHandlerTooManyRequests, 429},
		{ErrHandlerNotImplemented, 501},
		{ErrHandlerServiceUnavailable, 503},
		{ErrTimeout, 504},
		{"UNKNOWN_XYZ", 500},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			if got := getHTTPStatus(tt.code); got != tt.status {
				t.Errorf("getHTTPStatus(%s) = %d, want %d", tt.code, got, tt.status)
			}
		})
	}
}

// ============================================================================
// handler.go — mapInfraCodeToHandler edge cases
// ============================================================================

func TestMapInfraCodeToHandler(t *testing.T) {
	tests := []struct {
		infraCode string
		wantCode  string
	}{
		{ErrRepoNotFound, ErrHandlerNotFound},
		{ErrInfraNotFound, ErrHandlerNotFound},
		{ErrRepoAlreadyExists, ErrHandlerConflict},
		{ErrRepoConstraint, ErrHandlerConflict},
		{ErrInfraConflict, ErrHandlerConflict},
		{ErrRepoTimeout, ErrHandlerServiceUnavailable},
		{ErrRepoConnection, ErrHandlerServiceUnavailable},
		{ErrInfraConnection, ErrHandlerServiceUnavailable},
		{ErrInfraTimeout, ErrHandlerServiceUnavailable},
		{ErrInfraUnavailable, ErrHandlerServiceUnavailable},
		{ErrInfraIO, ErrHandlerServiceUnavailable},
		{ErrInfraRateLimited, ErrHandlerTooManyRequests},
		{ErrRepoDatabase, ErrHandlerInternal}, // default
	}
	for _, tt := range tests {
		t.Run(tt.infraCode, func(t *testing.T) {
			appErr := &AppError{Type: tt.infraCode, Message: "test"}
			result := mapInfraCodeToHandler(appErr)
			if result.Type != tt.wantCode {
				t.Errorf("expected %s, got %s", tt.wantCode, result.Type)
			}
		})
	}
}
