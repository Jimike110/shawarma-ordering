package app

import (
	"context"

	"database/sql"
	"encoding/json"
	"time"
)

type Shop struct {
	ID               int64          `json:"id"`
	Slug             string         `json:"slug"`
	Published        bool           `json:"published"`
	Archived         bool           `json:"archived"`
	OwnerStopped     bool           `json:"owner_stopped"`
	StopReason       string         `json:"stop_reason"`
	Settings         Settings       `json:"settings"`
	Role             string         `json:"role,omitempty"`
	Accepting        bool           `json:"accepting_orders"`
	Message          string         `json:"intake_message"`
	Counts           map[string]int `json:"counts,omitempty"`
	IntakeBlockers   []string       `json:"intake_blockers"`
	MenuRevision     string         `json:"menu_revision,omitempty"`
	NextIntakeChange *time.Time     `json:"next_intake_change,omitempty"`
}

func (s *Store) Shop(ctx context.Context, id int64) (Shop, error) {
	p, e := readShop(s.DB.QueryRowContext(ctx, shopRead+" WHERE st.id=$1", id))
	if e == sql.ErrNoRows {
		return p, ErrMissing
	}
	return p, e
}

const shopRead = `SELECT st.id,st.slug,st.published,st.archived,st.owner_stopped,st.stop_reason,
 to_jsonb(cfg),pv.current_version IS NOT NULL,rev.menu_revision::text
 FROM stores st JOIN settings cfg ON cfg.id=st.id
 CROSS JOIN privacy_settings pv JOIN store_revisions rev ON rev.store_id=st.id`

func readShop(row interface{ Scan(...any) error }) (Shop, error) {
	var p Shop
	var raw []byte
	var ready bool
	e := row.Scan(&p.ID, &p.Slug, &p.Published, &p.Archived, &p.OwnerStopped, &p.StopReason, &raw, &ready, &p.MenuRevision)
	if e != nil {
		return p, e
	}
	if e = json.Unmarshal(raw, &p.Settings); e != nil {
		return p, e
	}
	now := time.Now()
	p.NextIntakeChange = p.Settings.nextIntakeChange(now)
	p.Accepting, p.Message = p.Intake(now)
	if !ready {
		p.Accepting = false
		p.Message = "Оператор ещё не опубликовал документы. Приём новых заказов недоступен."
	}
	p.IntakeBlockers = p.Blockers(now, ready)
	return p, nil
}

// Blockers explain every independent intake condition without changing enforcement.
func (s Shop) Blockers(now time.Time, privacyReady bool) []string {
	out := []string{}
	if s.Archived {
		out = append(out, "archived")
	}
	if !s.Published {
		out = append(out, "unpublished")
	}
	if !privacyReady {
		out = append(out, "privacy_unpublished")
	}
	if s.OwnerStopped {
		out = append(out, "owner_stopped")
	}
	if s.Settings.Paused {
		out = append(out, "paused")
	}
	schedule := s.Settings
	schedule.Paused = false
	if open, _ := schedule.Intake(now); !open {
		out = append(out, "outside_hours")
	}
	return out
}

func (s Shop) Intake(now time.Time) (bool, string) {
	if s.Archived || !s.Published {
		return false, "Точка пока не принимает заказы."
	}
	if s.OwnerStopped {
		return false, "Приём заказов остановлен владельцем."
	}
	return s.Settings.Intake(now)
}

func (s *Store) Shops(ctx context.Context, public bool) ([]Shop, error) {
	rows, e := s.DB.QueryContext(ctx, shopRead+` WHERE (NOT $1 OR (st.published AND NOT st.archived))
 AND ($2 OR st.id=$3) ORDER BY st.id`, public, public || actor(ctx).Owner, actor(ctx).KitchenStoreID)
	if e != nil {
		return nil, e
	}
	out := []Shop{}
	for rows.Next() {
		p, err := readShop(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		if public {
			p.StopReason = ""
		} else {
			p.Role = actor(ctx).Role(p.ID)
			p.Counts = map[string]int{}
		}
		out = append(out, p)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	if public || len(out) == 0 {
		return out, nil
	}
	ids := make([]int64, 0, len(out))
	byID := map[int64]*Shop{}
	for i := range out {
		ids = append(ids, out[i].ID)
		byID[out[i].ID] = &out[i]
	}
	r, e := s.DB.QueryContext(ctx, `SELECT store_id,status,count(*),
 count(*) FILTER (WHERE status IN ('new','preparing') AND estimated_ready_at<now())
 FROM orders WHERE store_id=ANY($1) AND status IN ('new','preparing','ready') GROUP BY store_id,status`, ids)
	if e != nil {
		return nil, e
	}
	defer r.Close()
	for r.Next() {
		var sid int64
		var status string
		var count, late int
		if e = r.Scan(&sid, &status, &count, &late); e != nil {
			return nil, e
		}
		p := byID[sid]
		p.Counts[status] = count
		p.Counts["overdue"] += late
	}
	if e = r.Err(); e != nil {
		return nil, e
	}
	return out, nil
}
