package httpapi

import (
	"net/http"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

func (a *Handler) listPayments(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	items, err := a.service.ListPayments(r.Context(), account.ID, id)
	respond(w, http.StatusOK, items, err)
}

func (a *Handler) createPayment(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	var input model.PaymentInput
	if !readJSON(w, r, &input) {
		return
	}
	item, replayed, err := a.service.CreatePayment(r.Context(), account.ID, id, r.Header.Get("Idempotency-Key"), input)
	status := http.StatusCreated
	if replayed {
		status = http.StatusOK
	}
	respond(w, status, item, err)
}

func (a *Handler) updatePayment(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	paymentID, ok := readPathID(w, r, "payment_id")
	if !ok {
		return
	}
	var input model.PaymentUpdate
	if !readJSON(w, r, &input) {
		return
	}
	item, err := a.service.UpdatePayment(r.Context(), account.ID, id, paymentID, input)
	respond(w, http.StatusOK, item, err)
}

func (a *Handler) deletePayment(w http.ResponseWriter, r *http.Request, account model.User) {
	id, ok := readID(w, r)
	if !ok {
		return
	}
	paymentID, ok := readPathID(w, r, "payment_id")
	if !ok {
		return
	}
	if err := a.service.DeletePayment(r.Context(), account.ID, id, paymentID); err != nil {
		respondError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
