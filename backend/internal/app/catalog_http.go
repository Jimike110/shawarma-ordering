package app

import (
	"net/http"
	"time"
)

func (a *API) menu(w http.ResponseWriter, r *http.Request) {
	// Read the revision before content: concurrent edits may cause one extra
	// refresh, but must never label an older catalogue with a newer revision.
	shop, e := a.Store.Shop(r.Context(), shopID(r.Context()))
	if e != nil {
		fail(w, e)
		return
	}
	p, e := a.Store.Products(r.Context())
	if e != nil {
		fail(w, e)
		return
	}
	if actor(r.Context()).ID == 0 {
		shop.StopReason = ""
	}
	response := menuMetadata(shop)
	response["products"] = p
	reply(w, 200, response)
}

func menuMetadata(shop Shop) map[string]any {
	ready := true
	for _, b := range shop.IntakeBlockers {
		if b == "privacy_unpublished" {
			ready = false
		}
	}
	return map[string]any{"settings": shop.Settings, "accepting_orders": shop.Accepting, "intake_message": shop.Message,
		"estimated_minutes": shop.Settings.PrepMinutes, "store": shop, "privacy_ready": ready, "menu_revision": shop.MenuRevision,
		"next_intake_change": shop.NextIntakeChange}
}

func (s Settings) nextIntakeChange(now time.Time) *time.Time {
	if !s.ScheduleEnabled {
		return nil
	}
	s.Paused = false
	local := now.In(time.FixedZone("MSK", 3*60*60))
	midnight := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, local.Location())
	var next *time.Time
	// Include yesterday for overnight closing, and next week for a weekly schedule.
	for day := -1; day <= 7; day++ {
		base := midnight.AddDate(0, 0, day)
		for _, h := range s.OpeningHours {
			if int(base.Weekday()) != h.Day || h.Open == h.Close {
				continue
			}
			start, e := time.Parse("15:04", h.Open)
			if e != nil {
				continue
			}
			end, e := time.Parse("15:04", h.Close)
			if e != nil {
				continue
			}
			open := base.Add(time.Duration(start.Hour()*60+start.Minute()) * time.Minute)
			close := base.Add(time.Duration(end.Hour()*60+end.Minute()) * time.Minute)
			if h.Open > h.Close {
				close = close.AddDate(0, 0, 1)
			}
			for _, candidate := range []time.Time{open, close} {
				before, _ := s.Intake(candidate.Add(-time.Nanosecond))
				after, _ := s.Intake(candidate)
				if candidate.After(now) && before != after && (next == nil || candidate.Before(*next)) {
					v := candidate.UTC()
					next = &v
				}
			}
		}
	}
	return next
}

func (a *API) menuState(w http.ResponseWriter, r *http.Request) {
	shop, e := a.Store.Shop(r.Context(), shopID(r.Context()))
	if e != nil {
		fail(w, e)
		return
	}
	if actor(r.Context()).ID == 0 {
		shop.StopReason = ""
	}
	reply(w, 200, menuMetadata(shop))
}

func (a *API) saveSettings(w http.ResponseWriter, r *http.Request) {
	var s Settings
	if !decode(w, r, &s) {
		return
	}
	if e := s.Validate(); e != nil {
		fail(w, e)
		return
	}
	if e := a.Store.SaveSettings(r.Context(), s); e != nil {
		fail(w, e)
		return
	}
	reply(w, 200, s)
}
