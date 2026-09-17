# Security Policy

## Supported versions

The latest minor release receives security fixes.

## Reporting a vulnerability

Please report security issues privately by opening a
[GitHub security advisory](https://github.com/bakhod1r/errorx/security/advisories/new)
rather than a public issue. You can expect an initial response within a few
days.

## Scope note

`AppError` carries structured fields, request context, and stack frames. Those
are meant for logs and alerting, not for API responses — return
`GetUserMessage(code, lang)` to clients, not `err.Error()`.
