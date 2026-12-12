package presentation

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/rulyotano/testing-envs/internal/application"
)

type environmentResponse struct {
	Name      string             `json:"name"`
	Owner     string             `json:"owner"`
	Status    application.Status `json:"status"`
	URL       string             `json:"url"`
	CreatedAt *time.Time         `json:"createdAt,omitempty"` // missing while deleting
	ExpiresAt *time.Time         `json:"expiresAt,omitempty"`
	Services  []serviceStatus    `json:"services"`
}

type serviceStatus struct {
	Name    string             `json:"name"`
	Branch  string             `json:"branch"`
	Commit  string             `json:"commit"`
	Status  application.Status `json:"status"`
	Message string             `json:"message,omitempty"`
	URL     string             `json:"url,omitempty"` // missing for environments created before service hosts
}

func (h *Handler) toResponse(v *application.EnvironmentView) environmentResponse {
	out := environmentResponse{
		Name: v.Name, Owner: v.Owner, Status: v.Status, URL: h.envs.URL(&v.Environment),
		Services: make([]serviceStatus, 0, len(v.Services)),
	}
	if !v.CreatedAt.IsZero() {
		out.CreatedAt, out.ExpiresAt = &v.CreatedAt, &v.ExpiresAt
	}
	for _, s := range v.Services {
		out.Services = append(out.Services, serviceStatus{
			Name: s.Name, Branch: s.Branch, Commit: s.Commit, Status: s.Status, Message: s.Message,
			URL: h.envs.HostURL(s.Host),
		})
	}
	return out
}

type selection struct {
	Name   string `json:"name"`
	Branch string `json:"branch"`
}

func selections(in []selection) []application.ServiceSelection {
	out := make([]application.ServiceSelection, 0, len(in))
	for _, s := range in {
		out = append(out, application.ServiceSelection{Name: s.Name, Branch: s.Branch})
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
		Name     string      `json:"name"`
		Services []selection `json:"services"`
	}
	if err := decode(r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	env, err := h.envs.Create(r.Context(), currentUser(r),
		application.CreateEnvironmentRequest{Name: req.Name, Services: selections(req.Services)})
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

func (h *Handler) updateEnvironment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Services []selection `json:"services"`
	}
	if err := decode(r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	env, err := h.envs.Update(r.Context(), currentUser(r), chi.URLParam(r, "name"), selections(req.Services))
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
