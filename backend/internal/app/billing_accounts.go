package app

import (
	"context"
	"database/sql"
	"strings"
	"unicode/utf8"
)

// ProvisionProvider is intentionally CLI-only. Shop owners cannot reset this account.
func (s *Store) ProvisionProvider(ctx context.Context, username, name, password string, recover bool) error {
	username = NormalizeUsername(username)
	if !usernamePattern.MatchString(username) || (!recover && (strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 100)) {
		return problem(400, "Проверьте логин и имя поставщика сервиса.")
	}
	hash, e := PasswordHash(password)
	if e != nil {
		return e
	}
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(184015)"); e != nil {
		return e
	}
	var id int64
	if recover {
		e = tx.QueryRowContext(ctx, "UPDATE staff_accounts SET password_hash=$1,active=true,password_required=false,temporary_until=NULL,version=version+1 WHERE username=$2 AND account_type='provider' RETURNING id", hash, username).Scan(&id)
	} else {
		var exists bool
		if e = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM staff_accounts WHERE account_type='provider' AND active)").Scan(&exists); e != nil {
			return e
		}
		if exists {
			return problem(409, "Поставщик уже создан. Используйте provider-recovery.")
		}
		e = tx.QueryRowContext(ctx, "INSERT INTO staff_accounts(username,display_name,password_hash,account_type) VALUES($1,$2,$3,'provider') RETURNING id", username, strings.TrimSpace(name), hash).Scan(&id)
	}
	if e == sql.ErrNoRows {
		return ErrMissing
	}
	if e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, "DELETE FROM sessions WHERE user_id=$1", id); e != nil {
		return e
	}
	if e = audit(ctx, tx, "provider.account", username); e != nil {
		return e
	}
	return tx.Commit()
}
