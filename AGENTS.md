# AGENTS — Testing Environments

Instructions for AI agents (Claude Code, Cursor, Copilot, Codex, etc.) working in this repository.

## Project Summary

Go web application to create and manage dynamic testing environments, deployed to Kubernetes by Argo CD (GitOps). Users authenticate, then create/view/update/delete environments based on role permissions. Vue 3 frontend in `web/`.

Design decisions live in [`ARCHITECTURE.md`](ARCHITECTURE.md); where it and this file disagree, it wins.

## Repository Layout

```
cmd/                        entry points (wire-up only)
internal/
  domain/                   entities, value objects, domain errors, repository interfaces
  application/              use-case services, DTOs, external service interfaces
  infrastructure/           Git repos, K8s status reader, image registry, users file, config
  presentation/             HTTP handlers, middleware, router, JSON types
pkg/                        shared utilities (no internal deps)
```

### Dependency rule

```
presentation → application → domain
infrastructure → domain, application
cmd → everything
```

Inner layers never import outer. Compiler enforces this via `internal/`.

## Decision Rules for Agents

| Situation | Where the code goes |
|-----------|---------------------|
| New entity or domain error | `domain/` |
| New use case | `application/` service |
| New external interface (repository, source control, registry) | Interface in `domain/` or `application/`; impl in `infrastructure/` |
| New HTTP endpoint | Handler in `presentation/`; thin, delegates to `application/` |
| New stored data | `infrastructure/git` repository (files in the GitOps repo) |
| New K8s read | `infrastructure/k8s`; called via `StatusReader` from `application/`. The API never writes to the cluster |
| Auth / permission change | Middleware in `presentation/` + permission check in `application/` service |

## Code Style (Go)

- `gofmt` / `goimports` always applied
- Errors: wrap with `%w`, use `errors.Is`/`errors.As`, define sentinels in `domain/`
- Interfaces: declared at point of consumption (small, 1–3 methods)
- Context: first arg on every IO function, propagate, never store in struct
- No global mutable state
- No business logic in `presentation/`

## Testing

- Every new function gets a table-driven unit test
- Fakes implement the interface manually; live in `testutil/` or `_test.go`
- Integration tests: build tag `//go:build integration`
- Run before finishing any task:
  ```
  go test ./...
  go vet ./...
  golangci-lint run
  ```

## Permissions Model

- `admin`: full CRUD on all environments
- `user`: CRUD on own environments only
- Permission checks live in `application/` service, not in `presentation/`
- Missing or invalid token → 401; valid user without permission → 403

## Never Do

- Call K8s APIs outside `infrastructure/`, or create cluster resources from the API (Argo CD does that)
- Store secrets in code or config files committed to git
- Skip error checks
- Add business logic to HTTP handlers
- Break the dependency rule (inner layer importing outer)
- Use `panic` outside `main` init

## Definition of Done

1. Feature works end-to-end
2. Unit tests pass for new logic
3. `go vet ./...` clean
4. `golangci-lint run` clean
5. No new linter suppressions without explaining comment
