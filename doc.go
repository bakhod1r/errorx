// Package errorx is a structured error toolkit for Go services.
//
// An [AppError] carries a stable string code, a numeric code, an HTTP status,
// a localized user-facing message, and arbitrary structured fields. It wraps an
// underlying error, so [errors.Is] and [errors.As] keep working across layers.
//
//	err := errorx.New(errorx.ErrNotFound, "user lookup failed").
//		WithField("user_id", id).
//		WithDetails("no row in users table")
//
//	if errorx.Is(err, errorx.ErrNotFound) {
//		errorx.WriteProblem(w, err, r.URL.Path)
//	}
//
// # HTTP responses
//
// Both halves of a response are written by this package. On success,
// [WriteOK], [WriteCreated], [WriteNoContent], and [WriteJSON] write the
// resource itself with no envelope; [WriteResult] takes a payload and an error
// and writes whichever applies, so a handler cannot send both or neither.
//
// [WriteProblem] writes an error as RFC 9457 problem details: the status, the
// application/problem+json content type, and a body holding only the vetted
// members (type, title, status, detail, instance, plus the code, numeric_code,
// and validation extensions). [AppError] marshals to the same shape, so the internal fields —
// Message, Fields, Err, Stack, Input, Output — cannot reach a client even by
// accident. An error that is not an AppError becomes an opaque 500, because an
// error that never passed through errorx has not been vetted for what it
// exposes. [SetProblemBaseURI] turns codes into dereferenceable type URIs;
// [SetProblemLanguage] picks the language of the title.
//
// [WriteProblemRequest] is the same thing driven by the request: it localizes
// the title from Accept-Language (see [NegotiateLanguage] and [WithLanguage])
// and echoes the context's request ID as a request_id member, so the client and
// the logs name the same request. [AppError.WithExtension] adds further RFC 9457
// §3.2 extension members, rendered at the document's top level; whatever must
// not reach a client goes in [AppError.WithField] instead.
//
// # Registry
//
// Every code is registered once with its severity, category, layer, retry
// policy, HTTP status, and per-language user message. Given a code alone the
// registry answers how to treat the error: [GetSeverity], [GetCategory],
// [GetLayer], [IsRetryable], [GetRetryPolicy], [ShouldAlertOps],
// [GetHTTPStatus], [GetNumericCode], and [GetUserMessage].
//
// errorx ships infrastructure codes only — repository, service, handler, and
// the external-service codes used by the adapters. Applications register their
// own codes at startup with [RegisterError], [RegisterErrors], or their
// panicking forms [MustRegisterError] and [MustRegisterErrors], and adjust
// individual codes with [ConfigureError], [UpdateUserMessage], and
// [SetHTTPStatus]:
//
//	errorx.MustRegisterError(errorx.CustomError{
//		Code: "USER_NOT_FOUND", Numeric: "6001", HTTPStatus: 404,
//		Severity: errorx.SeverityMedium, Category: errorx.CategoryData,
//		Layer: errorx.LayerDomain, ServiceCode: errorx.ErrServiceNotFound,
//		Message: errorx.UserMessage{En: "User not found."},
//	})
//
// A registered code then answers like a built-in one everywhere: [New] and
// [Wrap] resolve its status, severity, category, and localized message, and
// [WriteProblem] renders it. A definition the registry could not answer for is
// rejected instead of registered — see [RegisterError] for the rules — and
// [RegisterErrors] applies a batch all-or-nothing. [IsRegistered],
// [LookupError], and [RegisteredErrors] read the table back;
// [UnregisterError] removes a code completely. Registration is safe to call
// concurrently with error construction.
//
// [RegisterDomainCode] and [RegisterDomainCodes] are the older names for the
// same table, kept for compatibility; they perform no validation.
//
// [ValidateRegistry] and [ValidateRegistryErr] check the finished table for
// duplicate numeric codes, missing statuses or translations, and retry policies
// that contradict themselves.
//
// # Layers
//
// Errors are translated as they cross layers rather than leaked upward. Each
// layer has its own code set, a New/Wrap pair, and a mapper into the next layer:
//
//   - domain: DOMAIN_* codes, [NewDomainError], [WrapDomainError],
//     [MapDomainToServiceError]
//   - infrastructure: INFRA_* codes, [NewInfraError], [WrapInfraError],
//     [MapInfraToServiceError]
//   - repository: REPO_* codes, [NewRepoError], [WrapRepoError],
//     [MapRepoToServiceError]
//   - application: APP_* codes, [NewApplicationError], [WrapApplicationError],
//     [MapServiceToHandlerError]
//   - service, the three-layer name for the application layer: SERVICE_* codes,
//     [NewServiceError], [WrapServiceError], [MapServiceToHandlerError]
//   - handler, DDD's presentation layer: HANDLER_* codes, [NewHandlerError],
//     [WrapHandlerError], [WriteProblem], [MapToHTTPStatus]
//
// [MapToServiceError] and [MapToApplicationError] are the catch-alls: give
// either a domain, infrastructure, repository, or raw error and it returns the
// right AppError for that layer.
//
// Two rules govern the handoff. Business meaning travels: a DOMAIN_* or APP_*
// code reaches the handler intact, with its registered status and user message.
// Mechanism does not: an INFRA_* or REPO_* code is always translated at the
// boundary, so a client never sees "connection pool exhausted" — though the
// original error stays in the chain for [errors.Is] and for logs.
//
// [GetLayer] reports the layer of any code; [IsDomainError] and [IsInfraError]
// distinguish a violated business rule from a broken mechanism.
//
// Domain packages need not import errorx: a type satisfies [DomainError] just
// by having Error and Code methods, and [MapDomainToServiceError] accepts it.
// Register such codes with [RegisterDomainCode] and Layer set to [LayerDomain]
// so the registry classifies them without relying on the code prefix.
//
// # Multiple failures
//
// Two shapes, two tools. A request that fails validation in several places is
// collected with [NewValidation] and returned once, as an ordinary AppError
// whose Validation field lists every bad field:
//
//	v := errorx.NewValidation()
//	v.Add("email", errorx.ErrValidation, "must be an email")
//	v.Add("age", errorx.ErrInvalidInput, "must be at least 18")
//	if err := v.Err(); err != nil {
//		return err
//	}
//
// Independent operations that fail separately — a batch, a fan-out — are
// combined with [Join] into a [MultiError]. It behaves like the most serious
// member for status and message purposes, while errors.Is and errors.As still
// see them all. [AllCodes], [HasCode], [Split], and [Flatten] inspect the set;
// [RecordGlobal] and [ErrorChain.RecordAll] count each member rather than the
// aggregate.
//
// # Sub-packages
//
// Driver failures are normalized into an [AppError] by the adapters under
// ./adapter — postgres, mysql, mongo, clickhouse, sql, redis, minio, kafka,
// rabbitmq, nats, asynq, firebase, telegram, and eventbus — each exposing a
// HandleError function. Only the adapter you import pulls in its driver; the
// root package stays driver-free. Alert delivery lives in ./reporter, and error
// persistence in ./logwriter.
//
// Adapters classify on the driver's typed errors — a protocol code, an error
// number, a server label — never on error text, and they are built on the
// shared machinery in ./adapter and verified against ./adapter/adaptertest.
// Two properties hold across all of them: the original error stays wrapped so
// [errors.Is] still reaches the driver's sentinels, and driver text never
// reaches the client-facing Details field.
//
// An adapter picks its code family by what it talks to. Stores the application
// owns — databases, caches, object stores — classify into the REPO_* codes, so
// [MapRepoToServiceError] translates them upward like any other repository
// error. Somebody else's service — brokers, push providers, third-party APIs —
// classifies into an EXT_* code from the numeric blocks reserved in
// codes_external.go.
//
// # Observability
//
// [ErrorMetrics] counts errors by code, severity, and category.
// [ErrorHookManager] fans every recorded error out to hooks such as
// [LoggingHook], [AlertingHook], and [MetricsHook]. [ErrorChain] reconstructs
// the per-request error path, [SLOTracker] tracks error budgets, [Sampler]
// caps hot-code volume, and [RateMonitor] fires when the error rate spikes.
//
// # Retries
//
// [RetryWithBackoff] and friends drive retries from the registry, so only codes
// whose policy permits it are retried. [SafeExecute] converts a panic into an
// [AppError] via [RecoverFromPanic].
package errorx
