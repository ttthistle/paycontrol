package httpapi

import (
	"net/http"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

func (a *Handler) listReminders(w http.ResponseWriter, r *http.Request, account model.User) {
	items, err := a.service.ListReminders(r.Context(), account.ID)
	respond(w, http.StatusOK, items, err)
}
