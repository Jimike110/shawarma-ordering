package app

import (
	"net/http"
	"strconv"
	"strings"
)

func supportToken(r *http.Request) string {
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return ""
	}
	v := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
	if len(v) != 43 {
		return ""
	}
	for _, c := range v {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return ""
		}
	}
	return v
}
func (a *API) supportConfig(w http.ResponseWriter, r *http.Request) {
	p, e := a.Store.Privacy(r.Context())
	if e != nil {
		fail(w, e)
		return
	}
	ready := p.Current != nil && p.Current.Operator.Support && p.Current.SupportConsent != "" && len(a.Store.PrivacyKey) >= 32 && a.Store.JournalPath != ""
	var version int64
	var consent string
	if ready {
		version = p.Current.ID
		consent = p.Current.SupportConsent
	}
	reply(w, 200, map[string]any{"ready": ready, "consent_version": version, "consent": consent})
}
func (a *API) supportCustomer(w http.ResponseWriter, r *http.Request) {
	token := supportToken(r)
	if token == "" {
		fail(w, problem(401, "Для обращения нужна личная ссылка."))
		return
	}
	limit := 20
	if r.Method == "GET" {
		limit = 240
	}
	if !a.limit(w, r, "support-"+r.Method, limit) {
		return
	}
	digest := Hash(token)
	switch r.Method {
	case "GET":
		t, e := a.Store.supportThread(r.Context(), 0, digest)
		if e != nil {
			fail(w, e)
			return
		}
		reply(w, 200, t)
	case "DELETE":
		if e := a.Store.eraseSupportThread(r.Context(), 0, digest); e != nil {
			fail(w, e)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	case "POST":
		if r.URL.Path == "/api/support/threads" {
			if len(a.Store.PrivacyKey) < 32 || a.Store.JournalPath == "" {
				fail(w, problem(503, "Обращения пока не подключены."))
				return
			}
			var in SupportInput
			if !decode(w, r, &in) {
				return
			}
			t, e := a.Store.createSupport(r.Context(), digest, in)
			if e != nil {
				fail(w, e)
				return
			}
			reply(w, 201, t)
		} else {
			var in struct {
				Body string `json:"body"`
				Key  string `json:"request_key"`
			}
			if !decode(w, r, &in) {
				return
			}
			if e := a.Store.writeSupport(r.Context(), 0, digest, in.Body, in.Key, "reply", false); e != nil {
				fail(w, e)
				return
			}
			reply(w, 200, map[string]bool{"ok": true})
		}
	}
}
func (a *API) supportInbox(w http.ResponseWriter, r *http.Request) {
	sid, before := int64(0), int64(0)
	for k, dest := range map[string]*int64{"store_id": &sid, "before": &before} {
		if v := r.URL.Query().Get(k); v != "" {
			n, e := strconv.ParseInt(v, 10, 64)
			if e != nil || n < 1 {
				fail(w, problem(400, "Некорректный фильтр."))
				return
			}
			*dest = n
		}
	}
	status := r.URL.Query().Get("status")
	switch status {
	case "", "waiting", "answered", "closed":
	default:
		fail(w, problem(400, "Некорректный статус."))
		return
	}
	rows, e := a.Store.DB.QueryContext(r.Context(), `SELECT `+supportCols+` FROM support_threads t LEFT JOIN settings s ON s.id=t.store_id WHERE t.erased_at IS NULL AND t.expires_at>now() AND ($1::bigint=0 OR t.store_id=$1) AND ($2='' OR t.status=$2) AND ($3::bigint=0 OR t.id<$3) ORDER BY t.id DESC LIMIT 50`, sid, status, before)
	if e != nil {
		fail(w, e)
		return
	}
	defer rows.Close()
	result := []SupportThread{}
	for rows.Next() {
		t, err := scanSupport(rows)
		if err != nil {
			fail(w, err)
			return
		}
		result = append(result, t)
	}
	if e = rows.Err(); e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, result)
}
func (a *API) supportOwner(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	if r.Method == "GET" {
		t, e := a.Store.supportThread(r.Context(), id, "")
		if e != nil {
			fail(w, e)
			return
		}
		reply(w, 200, t)
		return
	}
	if r.Method == "DELETE" {
		if !a.recentPassword(w, r) {
			return
		}
		if e := a.Store.eraseSupportThread(r.Context(), id, ""); e != nil {
			fail(w, e)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
		return
	}
	var in struct {
		Body   string `json:"body"`
		Key    string `json:"request_key"`
		Action string `json:"action"`
	}
	if !decode(w, r, &in) {
		return
	}
	if in.Action != "reply" && in.Action != "close" {
		fail(w, problem(400, "Неизвестное действие."))
		return
	}
	if e := a.Store.writeSupport(r.Context(), id, "", in.Body, in.Key, in.Action, true); e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, map[string]bool{"ok": true})
}
