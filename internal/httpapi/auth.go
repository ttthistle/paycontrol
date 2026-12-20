package httpapi

import (
	"net"
	"net/http"
	"time"

	"github.com/alesya-vorobyeva/paycontrol/internal/model"
)

type credentials struct {
	Email                string  `json:"email"`
	Password             string  `json:"password"`
	PasswordConfirmation *string `json:"password_confirmation"`
}

func (a *Handler) readCredentials(w http.ResponseWriter, r *http.Request) (credentials, bool) {
	var input credentials
	ip, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		ip = r.RemoteAddr
	}
	if !a.limit.allow(ip, time.Now()) {
		w.Header().Set("Retry-After", "60")
		fail(w, http.StatusTooManyRequests, "Слишком много попыток. Подождите минуту")
		return input, false
	}
	ok := readJSON(w, r, &input)
	return input, ok
}

func (a *Handler) register(w http.ResponseWriter, r *http.Request) {
	input, ok := a.readCredentials(w, r)
	if !ok {
		return
	}
	// Старые клиенты API могут передать только почту и пароль.
	if input.PasswordConfirmation != nil && *input.PasswordConfirmation != input.Password {
		fail(w, http.StatusBadRequest, "Пароли не совпадают")
		return
	}
	account, session, err := a.service.Register(r.Context(), input.Email, input.Password, a.sessionToken(r))
	if err != nil {
		respondError(w, err)
		return
	}
	cookie := a.sessionCookie(session.Token)
	cookie.Expires = session.ExpiresAt
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusCreated, account)
}

func (a *Handler) login(w http.ResponseWriter, r *http.Request) {
	input, ok := a.readCredentials(w, r)
	if !ok {
		return
	}
	account, session, err := a.service.Login(r.Context(), input.Email, input.Password, a.sessionToken(r))
	if err != nil {
		respondError(w, err)
		return
	}
	cookie := a.sessionCookie(session.Token)
	cookie.Expires = session.ExpiresAt
	http.SetCookie(w, cookie)
	writeJSON(w, http.StatusOK, account)
}

func (a *Handler) logout(w http.ResponseWriter, r *http.Request) {
	if err := a.service.Logout(r.Context(), a.sessionToken(r)); err != nil {
		respondError(w, err)
		return
	}
	cookie := a.sessionCookie("")
	cookie.MaxAge = -1
	cookie.Expires = time.Unix(1, 0)
	http.SetCookie(w, cookie)
	w.WriteHeader(http.StatusNoContent)
}

func (a *Handler) sessionCookie(value string) *http.Cookie {
	name := "paycontrol_session"
	if a.secureCookies {
		name = "__Host-paycontrol_session"
	}
	return &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: a.secureCookies, SameSite: http.SameSiteLaxMode}
}

func (a *Handler) sessionToken(r *http.Request) string {
	cookie, err := r.Cookie(a.sessionCookie("").Name)
	if err != nil {
		return ""
	}
	return cookie.Value
}

// В закрытые обработчики передаём пользователя из проверенной сессии.
func (a *Handler) private(next func(http.ResponseWriter, *http.Request, model.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, err := a.service.SessionUser(r.Context(), a.sessionToken(r))
		if err != nil {
			respondError(w, err)
			return
		}
		next(w, r, account)
	}
}

func (a *Handler) me(w http.ResponseWriter, r *http.Request, account model.User) {
	writeJSON(w, http.StatusOK, account)
}

func (a *Handler) updateMe(w http.ResponseWriter, r *http.Request, account model.User) {
	var input struct {
		RemindersEnabled *bool   `json:"reminders_enabled"`
		DisplayName      *string `json:"display_name"`
	}
	if !readJSON(w, r, &input) {
		return
	}
	updated, err := a.service.UpdateProfile(r.Context(), account.ID, input.DisplayName, input.RemindersEnabled)
	respond(w, http.StatusOK, updated, err)
}
