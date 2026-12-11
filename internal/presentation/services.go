package presentation

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/rulyotano/testing-envs/internal/domain"
)

type serviceResponse struct {
	Name  string `json:"name"`
	Repo  string `json:"repo"`
	Image string `json:"image"`
}

func toService(s *domain.Service) serviceResponse {
	return serviceResponse{Name: s.Name, Repo: s.Repo, Image: s.Image}
}

func (h *Handler) listServices(w http.ResponseWriter, r *http.Request) {
	all, err := h.catalog.List(r.Context())
	if err != nil {
		respondError(w, r, err)
		return
	}
	out := make([]serviceResponse, 0, len(all))
	for _, s := range all {
		out = append(out, toService(s))
	}
	respond(w, http.StatusOK, out)
}

func (h *Handler) listBranches(w http.ResponseWriter, r *http.Request) {
	branches, err := h.catalog.Branches(r.Context(), chi.URLParam(r, "name"))
	if err != nil {
		respondError(w, r, err)
		return
	}
	respond(w, http.StatusOK, branches)
}

func (h *Handler) putService(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Repo  string `json:"repo"`
		Image string `json:"image"`
	}
	if err := decode(r, &req); err != nil {
		respondError(w, r, err)
		return
	}
	svc := &domain.Service{Name: chi.URLParam(r, "name"), Repo: req.Repo, Image: req.Image}
	if err := h.catalog.Put(r.Context(), currentUser(r), svc); err != nil {
		respondError(w, r, err)
		return
	}
	respond(w, http.StatusOK, toService(svc))
}

func (h *Handler) deleteService(w http.ResponseWriter, r *http.Request) {
	if err := h.catalog.Delete(r.Context(), currentUser(r), chi.URLParam(r, "name")); err != nil {
		respondError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
