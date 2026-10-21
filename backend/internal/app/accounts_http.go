package app

import "net/http"

// Kept for old clients; personal employee administration is no longer supported.
func (a *API) listAccounts(w http.ResponseWriter, r *http.Request) {
	users, e := a.Store.Accounts(r.Context())
	if e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, users)
}

func (a *API) saveAccount(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusGone, map[string]string{"error": "Личные аккаунты сотрудников больше не используются. Настройте общий вход точки в разделе «Доступ»."})
}

func (a *API) resetPassword(w http.ResponseWriter, r *http.Request) {
	reply(w, http.StatusGone, map[string]string{"error": "Пароль кухни меняется в разделе «Доступ». Владелец меняет свой пароль в меню аккаунта; восстановление доступно через административную команду."})
}
