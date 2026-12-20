package jukebox

// Owners' settings for personal music accounts.
//
// An account is on when its owner (or, unless they keep it to themselves,
// anyone) switches it on for the day. The owner may also have it:
//   - switch itself on every weekday (schedule "weekdays"), unless switched
//     off by hand that day;
//   - switch itself off at a time of day (offAt "HH:MM"), unless switched on
//     by hand after that time;
//   - decide what happens to requests waiting on it while it is off
//     (waiting): "fallback" plays another matched version where there is one,
//     "hold" keeps them until the account is back, "skip" moves them to the
//     failed list, where they can be tried again.
// A watcher publishes the queue whenever the accounts that are on change, so
// scheduled changes reach browsers and the scheduler without anyone acting.

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
)

const (
	waitFallback = "fallback"
	waitHold     = "hold"
	waitSkip     = "skip"
	// accountWatch is how often scheduled account changes are noticed.
	accountWatch = 20 * time.Second
)

// accountOn reports whether an account is on now.
func (s *Server) accountOn(row accountRow) bool {
	if row.Owner == "" || s.Inactive(row.Owner) {
		return false
	}
	now := s.Clock()
	manual := row.Session == s.SessionKey()
	on := row.Enabled
	if !manual {
		on = row.Schedule == "weekdays" && now.Weekday() != time.Saturday && now.Weekday() != time.Sunday
	}
	if at, ok := clockToday(now, row.OffAt); on && ok && !now.Before(at) {
		switchedOnSince := manual && row.Enabled && row.ChangedAt >= float64(at.Unix())
		on = switchedOnSince
	}
	return on
}

// clockToday is today's "HH:MM" in now's time zone.
func clockToday(now time.Time, clock string) (time.Time, bool) {
	var h, m int
	if len(clock) != 5 {
		return time.Time{}, false
	}
	if _, err := fmt.Sscanf(clock, "%02d:%02d", &h, &m); err != nil || h > 23 || m > 59 {
		return time.Time{}, false
	}
	return time.Date(now.Year(), now.Month(), now.Day(), h, m, 0, 0, now.Location()), true
}

// waitingPolicy is what an account's requests do while it is off.
func waitingPolicy(row accountRow) string {
	if row.Waiting == waitHold || row.Waiting == waitSkip {
		return row.Waiting
	}
	return waitFallback
}

// SetAccountSettings saves an owner's settings for their account.
func (s *Server) SetAccountSettings(source string, body M, person string) error {
	if s.Cfg.ReadOnly || !s.personalSource(source) {
		return userErr("Choose a music account.")
	}
	schedule, offAt, waiting := AnyStr(body["schedule"]), AnyStr(body["offAt"]), AnyStr(body["waiting"])
	ownerOnly, isBool := body["ownerOnly"].(bool)
	if schedule != "" && schedule != "weekdays" {
		return userErr("Choose when %s switches on.", Services[source])
	}
	if _, ok := clockToday(time.Now(), offAt); offAt != "" && !ok {
		return userErr("Choose a time for %s to switch off.", Services[source])
	}
	if waiting != waitFallback && waiting != waitHold && waiting != waitSkip {
		return userErr("Choose what happens to requests while %s is off.", Services[source])
	}
	if !isBool {
		return userErr("Choose who may switch %s on.", Services[source])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.accountRows()
	if err != nil {
		return err
	}
	if rows[source].Owner != person {
		return userErr("Only %s's owner can change its settings.", Services[source])
	}
	_, err = s.db().NewQuery(`UPDATE source_access SET schedule = {:schedule}, offAt = {:offAt}, waiting = {:waiting},
		ownerOnly = {:ownerOnly} WHERE source = {:source}`).Bind(dbx.Params{"source": source, "schedule": schedule,
		"offAt": offAt, "waiting": waiting, "ownerOnly": ownerOnly}).Execute()
	return err
}

// skipOffRequests moves waiting requests on accounts set to "skip" that
// cannot play now to the failed list.
func (s *Server) skipOffRequests() error {
	waiting, err := s.waiting()
	if err != nil {
		return err
	}
	enabled, rows, links, err := s.versionContext()
	if err != nil {
		return err
	}
	for _, r := range waiting {
		source := ServiceKey(Str(r.Track, "service"))
		row, personal := rows[source]
		if !personal || waitingPolicy(row) != waitSkip || enabled[source] {
			continue
		}
		if _, ok := s.requestVersion(r, enabled, rows, links); ok {
			continue
		}
		s.mu.Lock()
		_, err := s.db().NewQuery(`UPDATE requests SET played = -1, error = {:error} WHERE number = {:id} AND played = 0`).
			Bind(dbx.Params{"id": r.ID, "error": Services[source] + " was switched off."}).Execute()
		s.mu.Unlock()
		if err != nil {
			return err
		}
	}
	return nil
}

// accountsChanged follows a change to which accounts are on, by hand or by schedule.
func (s *Server) accountsChanged() {
	if !s.Cfg.ReadOnly {
		s.Engine.gate.Lock()
		if err := s.skipOffRequests(); err != nil {
			s.App.Logger().Warn("skip off requests", "error", err.Error())
		}
		s.Engine.gate.Unlock()
	}
	s.wakeLinking()
	s.publishLibrarySoon()
	s.PublishQueue()
	s.offer("presence")
}

// watchAccounts notices scheduled changes (a weekday morning, a switch-off time).
func (s *Server) watchAccounts(ctx context.Context) {
	last := strings.Join(s.EnabledSources(nil), ",")
	ticker := time.NewTicker(accountWatch)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			now := strings.Join(s.EnabledSources(nil), ",")
			if now != last {
				last = now
				s.accountsChanged()
			}
		}
	}
}
