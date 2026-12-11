package presentation

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/rulyotano/testing-envs/internal/domain"
)

var errorCodes = []struct {
	err    error
	status int
	code   string
}{
	{domain.ErrInvalidInput, http.StatusBadRequest, "INVALID_INPUT"},
	{domain.ErrUnauthenticated, http.StatusUnauthorized, "UNAUTHENTICATED"},
	{domain.ErrForbidden, http.StatusForbidden, "FORBIDDEN"},
	{domain.ErrEnvironmentNotFound, http.StatusNotFound, "ENV_NOT_FOUND"},
	{domain.ErrServiceNotFound, http.StatusNotFound, "SERVICE_NOT_FOUND"},
	{domain.ErrEnvironmentExists, http.StatusConflict, "ENV_EXISTS"},
	{domain.ErrEnvironmentDeleting, http.StatusConflict, "ENV_DELETING"},
	{domain.ErrEnvironmentLimit, http.StatusConflict, "ENV_LIMIT_REACHED"},
	{domain.ErrConflict, http.StatusConflict, "CONFLICT"},
	{domain.ErrBranchNotFound, http.StatusUnprocessableEntity, "BRANCH_NOT_FOUND"},
	{domain.ErrInvalidServiceConfig, http.StatusUnprocessableEntity, "INVALID_SERVICE_CONFIG"},
	{domain.ErrMissingDependency, http.StatusUnprocessableEntity, "MISSING_DEPENDENCY"},
	{domain.ErrRouteConflict, http.StatusUnprocessableEntity, "ROUTE_CONFLICT"},
	{domain.ErrGitUnavailable, http.StatusBadGateway, "GIT_UNAVAILABLE"},
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Warn("writing response", "error", err)
	}
}

func respondError(w http.ResponseWriter, r *http.Request, err error) {
	status, code, msg := http.StatusInternalServerError, "INTERNAL", "internal error"
	for _, e := range errorCodes {
		if errors.Is(err, e.err) {
			status, code, msg = e.status, e.code, err.Error()
			break
		}
	}
	if status >= http.StatusInternalServerError {
		slog.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		if code == "GIT_UNAVAILABLE" {
			msg = domain.ErrGitUnavailable.Error() // the details can contain URLs
		}
	}
	respond(w, status, map[string]string{"error": msg, "code": code})
}
