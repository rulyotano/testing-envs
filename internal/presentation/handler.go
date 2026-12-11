// Package presentation is the HTTP API.
package presentation

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/rulyotano/testing-envs/internal/application"
	"github.com/rulyotano/testing-envs/internal/domain"
)

const maxBodyBytes = 64 << 10

// Handler serves the API.
type Handler struct {
	envs *application.EnvironmentService
	auth *application.AuthService
}

// NewRouter returns the API routes.
func NewRouter(envs *application.EnvironmentService, auth *application.AuthService) http.Handler {
	h := &Handler{envs: envs, auth: auth}
	r := chi.NewRouter()
	r.Use(logRequests, middleware.Recoverer, limitBody)
	r.Route("/api", func(r chi.Router) {
		r.Post("/login", h.login)
		r.Group(func(r chi.Router) {
			r.Use(h.authenticate)
			r.Get("/me", h.me)
			r.Get("/environments", h.listEnvironments)
			r.Post("/environments", h.createEnvironment)
			r.Get("/environments/{name}", h.getEnvironment)
			r.Delete("/environments/{name}", h.deleteEnvironment)
		})
	})
	return r
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		slog.Info("request", "method", r.Method, "path", r.URL.Path, "status", ww.Status(), "duration", time.Since(start))
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

type ctxKey string

const ctxUserKey ctxKey = "user"

func (h *Handler) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			respondError(w, r, fmt.Errorf("%w: no bearer token", domain.ErrUnauthenticated))
			return
		}
		user, err := h.auth.Authenticate(r.Context(), token)
		if err != nil {
			respondError(w, r, err)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxUserKey, user)))
	})
}

// currentUser must only be used behind the authenticate middleware.
func currentUser(r *http.Request) *domain.User {
	return r.Context().Value(ctxUserKey).(*domain.User)
}

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("%w: malformed JSON body", domain.ErrInvalidInput)
	}
	return nil
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decode(r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	token, err := h.auth.Login(r.Context(), req.Username, req.Password)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respond(w, http.StatusOK, map[string]string{"token": token})
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	respond(w, http.StatusOK, map[string]string{"username": user.Username, "role": string(user.Role)})
}

type environmentResponse struct {
	Name      string            `json:"name"`
	Owner     string            `json:"owner"`
	URL       string            `json:"url"`
	CreatedAt time.Time         `json:"createdAt"`
	ExpiresAt time.Time         `json:"expiresAt"`
	Services  []serviceResponse `json:"services"`
}

type serviceResponse struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
	Commit string `json:"commit"`
}

func (h *Handler) toResponse(env *domain.Environment) environmentResponse {
	out := environmentResponse{
		Name: env.Name, Owner: env.Owner, URL: h.envs.URL(env),
		CreatedAt: env.CreatedAt, ExpiresAt: env.ExpiresAt,
		Services: make([]serviceResponse, 0, len(env.Services)),
	}
	for _, s := range env.Services {
		out.Services = append(out.Services, serviceResponse{Name: s.Name, Branch: s.Branch, Commit: s.Commit})
	}
	return out
}

func (h *Handler) listEnvironments(w http.ResponseWriter, r *http.Request) {
	owner := r.URL.Query().Get("owner")
	if owner == "me" {
		owner = currentUser(r).Username
	}
	envs, err := h.envs.List(r.Context(), owner)
	if err != nil {
		respondError(w, r, err)
		return
	}
	out := make([]environmentResponse, 0, len(envs))
	for _, env := range envs {
		out = append(out, h.toResponse(env))
	}
	respond(w, http.StatusOK, out)
}

func (h *Handler) createEnvironment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Services []struct {
			Name   string `json:"name"`
			Branch string `json:"branch"`
		} `json:"services"`
	}
	if err := decode(r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	create := application.CreateEnvironmentRequest{Name: req.Name}
	for _, s := range req.Services {
		create.Services = append(create.Services, application.ServiceSelection{Name: s.Name, Branch: s.Branch})
	}
	env, err := h.envs.Create(r.Context(), currentUser(r), create)
	if err != nil {
		respondError(w, r, err)
		return
	}
	respond(w, http.StatusCreated, h.toResponse(env))
}

func (h *Handler) getEnvironment(w http.ResponseWriter, r *http.Request) {
	env, err := h.envs.Get(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	respond(w, http.StatusOK, h.toResponse(env))
}

func (h *Handler) deleteEnvironment(w http.ResponseWriter, r *http.Request) {
	if err := h.envs.Delete(r.Context(), currentUser(r), chi.URLParam(r, "name")); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}
