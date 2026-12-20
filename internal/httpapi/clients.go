package httpapi

import (
	"net/http"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

func (a *Handler) listClients(w http.ResponseWriter, r *http.Request, account model.User) {
	includeArchived, ok := readIncludeArchived(w, r)
	if !ok {
		return
	}
	items, err := a.service.ListClients(r.Context(), account.ID, includeArchived)
	respond(w, http.StatusOK, items, err)
}

func (a *Handler) getClient(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	item, err := a.service.GetClient(r.Context(), account.ID, id)
	respond(w, http.StatusOK, item, err)
}

func (a *Handler) createClient(w http.ResponseWriter, r *http.Request, account model.User) {
	var input model.ClientInput
	if !readJSON(w, r, &input) {
		return
	}
	item, err := a.service.CreateClient(r.Context(), account.ID, input)
	respond(w, http.StatusCreated, item, err)
}

func (a *Handler) updateClient(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var input model.ClientInput
	if !readJSON(w, r, &input) {
		return
	}
	item, err := a.service.UpdateClient(r.Context(), account.ID, id, input)
	respond(w, http.StatusOK, item, err)
}

func (a *Handler) deleteClient(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	if err := a.service.DeleteClient(r.Context(), account.ID, id); err != nil {
		respondError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
