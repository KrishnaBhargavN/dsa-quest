package api

import (
	"errors"
	"net/http"

	"dsaquest/internal/store"
)

// Room for the longest allowed page with every character escaped.
const maxTheoryRequest = 12*store.MaxTheoryBody + 16<<10

func (s *Server) theoryPages(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	pages, err := s.store.TheoryPages(r.Context(), q.Get("search"), q.Get("topic"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, pages)
}

func (s *Server) theoryPage(w http.ResponseWriter, r *http.Request) {
	p, err := s.store.Theory(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) createTheory(w http.ResponseWriter, r *http.Request) {
	var in store.TheoryCreate
	if err := readJSONUpTo(r, &in, maxTheoryRequest); err != nil {
		writeErr(w, http.StatusBadRequest, "that page is too long or unreadable")
		return
	}
	p, err := s.store.CreateTheory(r.Context(), in, s.now())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) updateTheory(w http.ResponseWriter, r *http.Request) {
	var in store.TheoryUpdate
	if err := readJSONUpTo(r, &in, maxTheoryRequest); err != nil {
		writeErr(w, http.StatusBadRequest, "that page is too long or unreadable")
		return
	}
	p, err := s.store.UpdateTheory(r.Context(), r.PathValue("id"), in, s.now())
	var changed store.TheoryChangedError
	if errors.As(err, &changed) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": changed.Error(), "currentPage": changed.Current})
		return
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) deleteTheory(w http.ResponseWriter, r *http.Request) {
	if err := s.store.DeleteTheory(r.Context(), r.PathValue("id")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
