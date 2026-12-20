package httpapi

import (
	"net/http"
	"strconv"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

func (a *Handler) listObligations(w http.ResponseWriter, r *http.Request, account model.User) {
	filter, ok := readFilters(w, r)
	if !ok {
		return
	}
	includeArchived, ok := readIncludeArchived(w, r)
	if !ok {
		return
	}
	items, err := a.service.ListObligations(r.Context(), account.ID, filter, includeArchived)
	respond(w, http.StatusOK, items, err)
}

func readFilters(w http.ResponseWriter, r *http.Request) (model.ObligationFilter, bool) {
	query := r.URL.Query()
	filter := model.ObligationFilter{Status: query.Get("status"), DueFrom: query.Get("due_from"), DueTo: query.Get("due_to")}
	if clientID := query.Get("client_id"); clientID != "" {
		id, err := strconv.ParseInt(clientID, 10, 64)
		if err != nil || id < 1 {
			fail(w, http.StatusBadRequest, "client_id должен быть положительным целым числом")
			return filter, false
		}
		filter.ClientID = id
	}
	return filter, true
}

func (a *Handler) getObligation(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	item, err := a.service.GetObligation(r.Context(), account.ID, id)
	respond(w, http.StatusOK, item, err)
}

func (a *Handler) createObligation(w http.ResponseWriter, r *http.Request, account model.User) {
	var input model.ObligationInput
	if !readJSON(w, r, &input) {
		return
	}
	item, err := a.service.CreateObligation(r.Context(), account.ID, input)
	respond(w, http.StatusCreated, item, err)
}

func (a *Handler) updateObligation(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var input model.ObligationInput
	if !readJSON(w, r, &input) {
		return
	}
	item, err := a.service.UpdateObligation(r.Context(), account.ID, id, input)
	respond(w, http.StatusOK, item, err)
}

func (a *Handler) archiveObligation(w http.ResponseWriter, r *http.Request, account model.User) {
	a.setObligationArchived(w, r, account, true)
}

func (a *Handler) restoreObligation(w http.ResponseWriter, r *http.Request, account model.User) {
	a.setObligationArchived(w, r, account, false)
}

func (a *Handler) deleteObligation(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	if err := a.service.DeleteObligation(r.Context(), account.ID, id); err != nil {
		respondError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Handler) setObligationArchived(w http.ResponseWriter, r *http.Request, account model.User, archived bool) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	if err := a.service.SetObligationArchived(r.Context(), account.ID, id, archived); err != nil {
		respondError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *Handler) dashboard(w http.ResponseWriter, r *http.Request, account model.User) {
	filter, ok := readFilters(w, r)
	if !ok {
		return
	}
	data, err := a.service.Dashboard(r.Context(), account.ID, filter)
	respond(w, http.StatusOK, data, err)
}
