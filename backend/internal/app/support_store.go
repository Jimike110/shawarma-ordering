package app

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type SupportMessage struct {
	ID        int64     `json:"id"`
	Sender    string    `json:"sender"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}
type SupportThread struct {
	ID        int64            `json:"id"`
	StoreID   *int64           `json:"store_id"`
	Address   string           `json:"address"`
	Topic     string           `json:"topic"`
	Status    string           `json:"status"`
	CreatedAt time.Time        `json:"created_at"`
	UpdatedAt time.Time        `json:"updated_at"`
	ExpiresAt time.Time        `json:"expires_at"`
	Messages  []SupportMessage `json:"messages,omitempty"`
}
type SupportInput struct {
	StoreID    int64  `json:"store_id"`
	Topic      string `json:"topic"`
	Body       string `json:"body"`
	RequestKey string `json:"request_key"`
	Version    int64  `json:"consent_version"`
	Accepted   bool   `json:"accepted"`
}

func supportMessageValid(body, key string) bool {
	if !utf8.ValidString(body) || utf8.RuneCountInString(strings.TrimSpace(body)) < 1 || utf8.RuneCountInString(body) > 2000 || len(key) < 16 || len(key) > 80 {
		return false
	}
	for _, c := range key {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	for _, c := range body {
		if unicode.IsControl(c) && c != '\n' && c != '\t' && c != '\r' {
			return false
		}
	}
	return true
}

const supportCols = `t.id,t.store_id,COALESCE(s.address,''),t.topic,t.status,t.created_at,t.updated_at,t.expires_at`

func scanSupport(row interface{ Scan(...any) error }) (SupportThread, error) {
	var t SupportThread
	e := row.Scan(&t.ID, &t.StoreID, &t.Address, &t.Topic, &t.Status, &t.CreatedAt, &t.UpdatedAt, &t.ExpiresAt)
	return t, e
}
func (s *Store) supportThread(ctx context.Context, id int64, digest string) (SupportThread, error) {
	// Private tokens grant only this conversation, never order or staff access.
	t, e := scanSupport(s.DB.QueryRowContext(ctx, `SELECT `+supportCols+` FROM support_threads t LEFT JOIN settings s ON s.id=t.store_id WHERE ($1::bigint>0 AND t.id=$1 OR $2<>'' AND t.token_hash=$2) AND t.erased_at IS NULL AND t.expires_at>now()`, id, digest))
	if e == sql.ErrNoRows {
		return t, problem(404, "Обращение недоступно: ссылка неверна или срок хранения истёк.")
	}
	if e != nil {
		return t, e
	}
	rows, e := s.DB.QueryContext(ctx, "SELECT id,sender,body,created_at FROM support_messages WHERE thread_id=$1 ORDER BY id", t.ID)
	if e != nil {
		return t, e
	}
	defer rows.Close()
	t.Messages = []SupportMessage{}
	for rows.Next() {
		var m SupportMessage
		if e = rows.Scan(&m.ID, &m.Sender, &m.Body, &m.CreatedAt); e != nil {
			return t, e
		}
		t.Messages = append(t.Messages, m)
	}
	return t, rows.Err()
}
func (s *Store) createSupport(ctx context.Context, digest string, in SupportInput) (SupportThread, error) {
	var empty SupportThread
	if !supportMessageValid(in.Body, in.RequestKey) || !in.Accepted || in.Version < 1 || in.StoreID < 0 {
		return empty, problem(400, "Заполните сообщение и подтвердите отдельное согласие.")
	}
	switch in.Topic {
	case "order", "menu", "technical", "other":
	default:
		return empty, problem(400, "Выберите тему обращения.")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return empty, e
	}
	defer tx.Rollback()
	// All create/write/erase operations serialize with journal replay.
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock_shared(184020)"); e != nil {
		return empty, e
	}
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,184030))", digest); e != nil {
		return empty, e
	}
	var id int64
	e = tx.QueryRowContext(ctx, "SELECT id FROM support_threads WHERE token_hash=$1", digest).Scan(&id)
	if e == nil {
		var same bool
		e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM support_threads t JOIN support_messages m ON m.thread_id=t.id WHERE t.id=$1 AND t.erased_at IS NULL AND t.expires_at>now() AND COALESCE(t.store_id,0)=$2 AND t.topic=$3 AND t.version_id=$4 AND m.sender='customer' AND m.request_key=$5 AND m.body=$6)`, id, in.StoreID, in.Topic, in.Version, in.RequestKey, in.Body).Scan(&same)
		if e != nil {
			return empty, e
		}
		if !same {
			return empty, problem(409, "Ссылка уже использована. Откройте сохранённое обращение.")
		}
		if e = tx.Commit(); e != nil {
			return empty, e
		}
		return s.supportThread(ctx, id, "")
	}
	if e != sql.ErrNoRows {
		return empty, e
	}
	var ready bool
	e = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM privacy_settings ps JOIN privacy_versions p ON p.id=ps.current_version WHERE p.id=$1 AND p.support_consent<>'' AND (p.operator->>'support_messages')::boolean=true)`, in.Version).Scan(&ready)
	if e != nil {
		return empty, e
	}
	if !ready {
		return empty, problem(409, "Условия обращений изменились или не опубликованы. Обновите страницу.")
	}
	var sid any
	if in.StoreID > 0 {
		var valid bool
		e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM stores WHERE id=$1 AND published AND NOT archived)", in.StoreID).Scan(&valid)
		if e != nil {
			return empty, e
		}
		if !valid {
			return empty, problem(400, "Выберите доступную точку.")
		}
		sid = in.StoreID
	}
	e = tx.QueryRowContext(ctx, "INSERT INTO support_threads(token_hash,store_id,topic,version_id) VALUES($1,$2,$3,$4) RETURNING id", digest, sid, in.Topic, in.Version).Scan(&id)
	if e == nil {
		_, e = tx.ExecContext(ctx, "INSERT INTO support_messages(thread_id,request_key,sender,body) VALUES($1,$2,'customer',$3)", id, in.RequestKey, in.Body)
	}
	if e == nil {
		_, e = tx.ExecContext(ctx, "INSERT INTO support_evidence(thread_ref,version_id) VALUES($1,$2)", id, in.Version)
	}
	if e == nil {
		e = tx.Commit()
	}
	if e != nil {
		return empty, e
	}
	return s.supportThread(ctx, id, "")
}
func (s *Store) writeSupport(ctx context.Context, id int64, digest, body, key, action string, owner bool) error {
	if action != "close" && !supportMessageValid(body, key) {
		return problem(400, "Сообщение должно содержать от 1 до 2000 символов.")
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock_shared(184020)"); e != nil {
		return e
	}
	var tid int64
	var status string
	var sid sql.NullInt64
	e = tx.QueryRowContext(ctx, `SELECT id,status,store_id FROM support_threads WHERE ($1::bigint>0 AND id=$1 OR $2<>'' AND token_hash=$2) AND erased_at IS NULL AND expires_at>now() FOR UPDATE`, id, digest).Scan(&tid, &status, &sid)
	if e == sql.ErrNoRows {
		return problem(404, "Обращение недоступно или срок хранения истёк.")
	}
	if e != nil {
		return e
	}
	if action == "close" {
		status = "closed"
	} else {
		sender := "customer"
		var actorID any
		if owner {
			sender = "owner"
			actorID = actor(ctx).ID
		}
		var oldBody, oldSender string
		e = tx.QueryRowContext(ctx, "SELECT body,sender FROM support_messages WHERE thread_id=$1 AND request_key=$2", tid, key).Scan(&oldBody, &oldSender)
		if e == nil {
			if oldBody != body || oldSender != sender {
				return problem(409, "Ключ сообщения уже использован.")
			}
			return tx.Commit()
		}
		if e != sql.ErrNoRows {
			return e
		}
		var n int
		if e = tx.QueryRowContext(ctx, "SELECT count(*) FROM support_messages WHERE thread_id=$1", tid).Scan(&n); e != nil {
			return e
		}
		if n >= 100 {
			return problem(409, "Достигнут предел переписки. Создайте новое обращение.")
		}
		if _, e = tx.ExecContext(ctx, "INSERT INTO support_messages(thread_id,request_key,sender,body,actor_id) VALUES($1,$2,$3,$4,$5)", tid, key, sender, body, actorID); e != nil {
			return e
		}
		status = "waiting"
		if owner {
			status = "answered"
		}
	}
	if _, e = tx.ExecContext(ctx, "UPDATE support_threads SET status=$2,updated_at=now() WHERE id=$1", tid, status); e != nil {
		return e
	}
	if owner {
		if sid.Valid {
			ctx = shopContext(ctx, sid.Int64)
		}
		if e = audit(ctx, tx, "support."+action, fmt.Sprint(tid)); e != nil {
			return e
		}
	}
	return tx.Commit()
}
func eraseSupport(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, e := tx.ExecContext(ctx, "DELETE FROM support_messages WHERE thread_id=$1", id); e != nil {
		return e
	}
	// Keep a minimal keyed replay marker, without message content or receipt mapping.
	_, e := tx.ExecContext(ctx, "UPDATE support_threads SET status='erased',erased_at=COALESCE(erased_at,now()),store_id=NULL,topic='other' WHERE id=$1", id)
	return e
}
func (s *Store) eraseSupportThread(ctx context.Context, id int64, digest string) error {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(184020)"); e != nil {
		return e
	}
	var tid int64
	e = tx.QueryRowContext(ctx, "SELECT id FROM support_threads WHERE ($1::bigint>0 AND id=$1 OR $2<>'' AND token_hash=$2) FOR UPDATE", id, digest).Scan(&tid)
	if e == sql.ErrNoRows {
		return problem(404, "Обращение недоступно.")
	}
	if e != nil {
		return e
	}
	entry, e := s.journalEntry(ctx, tx, "support", tid, "erase", "request")
	if e != nil {
		return e
	}
	if e = eraseSupport(ctx, tx, tid); e == nil {
		e = recordDestruction(ctx, tx, entry)
	}
	if e != nil {
		return e
	}
	return tx.Commit()
}
func (s *Store) supportRetention(ctx context.Context, tx *sql.Tx, batch int) (int, error) {
	rows, e := tx.QueryContext(ctx, "SELECT id FROM support_threads WHERE erased_at IS NULL AND expires_at<=now() ORDER BY expires_at LIMIT $1 FOR UPDATE", batch)
	if e != nil {
		return 0, e
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			break
		}
		ids = append(ids, id)
	}
	if e == nil {
		e = rows.Err()
	}
	rows.Close()
	if e != nil {
		return 0, e
	}
	for _, id := range ids {
		entry, err := s.journalEntry(ctx, tx, "support", id, "erase", "retention")
		if err != nil {
			return 0, err
		}
		if e = eraseSupport(ctx, tx, id); e == nil {
			e = recordDestruction(ctx, tx, entry)
		}
		if e != nil {
			return 0, e
		}
	}
	_, e = tx.ExecContext(ctx, "DELETE FROM support_evidence WHERE thread_ref IN (SELECT thread_ref FROM support_evidence WHERE expires_at<=now() LIMIT $1)", batch)
	return len(ids), e
}
