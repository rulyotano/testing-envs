package domain

import "errors"

// Errors that callers can check for with errors.Is. The presentation layer maps each one to an
// HTTP status and code.
var (
	ErrInvalidInput         = errors.New("invalid input")
	ErrUnauthenticated      = errors.New("unauthenticated")
	ErrForbidden            = errors.New("forbidden")
	ErrEnvironmentNotFound  = errors.New("environment not found")
	ErrServiceNotFound      = errors.New("service not found")
	ErrUserNotFound         = errors.New("user not found")
	ErrEnvironmentExists    = errors.New("environment already exists")
	ErrEnvironmentDeleting  = errors.New("environment is still being deleted")
	ErrEnvironmentLimit     = errors.New("environment limit reached")
	ErrConflict             = errors.New("conflicting change, try again")
	ErrBranchNotFound       = errors.New("branch not found")
	ErrFileNotFound         = errors.New("file not found")
	ErrInvalidServiceConfig = errors.New("invalid service config")
	ErrMissingDependency    = errors.New("missing dependency")
	ErrRouteConflict        = errors.New("route conflict")
	ErrGitUnavailable       = errors.New("git server unavailable")
)
