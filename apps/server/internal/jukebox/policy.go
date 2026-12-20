package jukebox

// Playback and queue policy: the settings in internal/settings/playback.go,
// enforced here on the server. See docs/generalisation/playback.md.

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/settings"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/router"
)

// Grants is what a role may do on this instance: its built-in permissions
// with the playback policy applied.
//   - access.guestRequests off: guests lose queue.request;
//   - access.guestPlayback off: guests lose playback.control, playback.skip and playback.volume;
//   - playback.skip "own": only people who manage the queue keep playback.skip.
func (s *Server) Grants(role access.Role) access.Set {
	// The role's configured permissions, then the playback policy's limits on top.
	grants := s.Roles().Grants(role)
	if role == access.Guest {
		if !s.Settings.Bool(settings.AccessGuestRequests) {
			delete(grants, access.QueueRequest)
		}
		if !s.Settings.Bool(settings.AccessGuestPlayback) {
			delete(grants, access.PlaybackControl)
			delete(grants, access.PlaybackSkip)
			delete(grants, access.PlaybackVolume)
		}
	}
	if s.Settings.String(settings.PlaybackSkip) == settings.SkipOwn && !grants.Has(access.QueueManage) {
		delete(grants, access.PlaybackSkip)
	}
	return grants
}

// ---- Queue sessions ----------------------------------------------------------

// queueSessionID is the runtime record holding the last manual reset.
const queueSessionID = "queuesessions01"

// queueMark is a session started by hand (or pinned when resets became manual).
type queueMark struct {
	Key string  `json:"key"`
	At  float64 `json:"at"` // Unix seconds
}

type queueSessions struct {
	mu     sync.Mutex
	mark   queueMark
	loaded bool
}

// policyState is the playback policy's runtime state on the Server.
type policyState struct {
	sessions queueSessions
	capping  atomic.Bool // a volume turn-down is in flight
}

// SessionBoundary is the start of the queue session that contains now, for
// daily and scheduled resets: the latest reset time at or before now on the
// zone's wall clock, on a reset day. Its key is that day's date, so a day
// never has two sessions and the default (daily at 00:00) is the calendar day.
//
// Wall-clock arithmetic keeps daylight saving right: a reset time skipped by a
// spring-forward runs at the first instant after the gap, and one repeated by
// a fall-back runs once, at its first occurrence.
func SessionBoundary(now time.Time, zone *time.Location, mode, resetTime, resetDays string) (string, time.Time) {
	local := now.In(zone)
	after, err := settings.ParseClock(resetTime)
	if err != nil {
		after = 0
	}
	days := map[time.Weekday]bool{}
	if mode == settings.ResetScheduled {
		if parsed, err := settings.ParseWeekdays(resetDays); err == nil && len(parsed) > 0 {
			days = parsed
		}
	}
	hour, minute := int(after/time.Hour), int(after%time.Hour/time.Minute)
	for back := 0; back <= 7; back++ {
		day := time.Date(local.Year(), local.Month(), local.Day()-back, 12, 0, 0, 0, zone)
		if len(days) > 0 && !days[day.Weekday()] {
			continue
		}
		start := wallTime(day, hour, minute, zone)
		if !start.After(now) {
			return day.Format("2006-01-02"), start
		}
	}
	// Unreachable with at least one day set; the calendar day is a safe answer.
	return local.Format("2006-01-02"), time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, zone)
}

// wallTime is the first instant the zone's clock shows hour:minute on day. A
// time skipped by a forward change is the first instant after the gap; one
// repeated by a backward change is its first occurrence.
func wallTime(day time.Time, hour, minute int, zone *time.Location) time.Time {
	t := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, zone)
	same := func(c time.Time) bool {
		return c.Day() == day.Day() && c.Hour() == hour && c.Minute() == minute
	}
	if !same(t) {
		// In a gap: Go moved it forward by the gap; the gap ends where t's zone period starts.
		start, _ := t.ZoneBounds()
		if !start.IsZero() && start.Before(t) {
			return start
		}
		return t
	}
	for _, back := range []time.Duration{2 * time.Hour, time.Hour, 30 * time.Minute} {
		if earlier := t.Add(-back); same(earlier.In(zone)) {
			return earlier
		}
	}
	return t
}

// loadMark reads the last manual session; callers hold q.mu.
func (s *Server) loadMark() {
	q := &s.policy.sessions
	if q.loaded {
		return
	}
	q.loaded = true
	record, err := s.App.FindRecordById(Runtime, queueSessionID)
	if err != nil {
		return
	}
	_ = json.Unmarshal([]byte(record.GetString("state")), &q.mark)
}

// saveMark stores the manual session; callers hold q.mu.
func (s *Server) saveMark(mark queueMark) error {
	raw, _ := json.Marshal(mark)
	record, err := s.App.FindRecordById(Runtime, queueSessionID)
	if err != nil {
		collection, cerr := s.App.FindCollectionByNameOrId(Runtime)
		if cerr != nil {
			return cerr
		}
		record = core.NewRecord(collection)
		record.Id = queueSessionID
	}
	record.Set("state", string(raw))
	if err := s.App.Save(record); err != nil {
		return err
	}
	s.policy.sessions.mark = mark
	return nil
}

// QueueSession is the key of the queue's current session: requests, turns
// and the vibe belong to one session, and a new session starts with an empty
// queue. With daily or scheduled resets it is the date the session started;
// a manual reset starts one keyed by its own time. Account switches and stats
// still follow the calendar day (SessionKey).
func (s *Server) QueueSession() string {
	mode := s.Settings.String(settings.QueueReset)
	key, start := SessionBoundary(s.Cfg.Now(), s.Zone(), mode, s.Settings.String(settings.QueueResetTime), s.Settings.String(settings.QueueResetDays))
	q := &s.policy.sessions
	q.mu.Lock()
	defer q.mu.Unlock()
	s.loadMark()
	if mode == settings.ResetManual {
		if q.mark.Key == "" {
			// Resets just became manual: the session running now keeps going.
			if err := s.saveMark(queueMark{Key: key, At: float64(s.Cfg.Now().UnixMilli()) / 1000}); err != nil {
				s.App.Logger().Warn("queue session", "error", err)
			}
		}
		if q.mark.Key != "" {
			return q.mark.Key
		}
		return key
	}
	if q.mark.Key != "" && q.mark.At >= float64(start.UnixMilli())/1000 {
		return q.mark.Key
	}
	return key
}

// ResetQueue starts a new queue session now. What is playing finishes; the
// waiting requests, turns and the day's vibe stay with the old session.
func (s *Server) ResetQueue() (string, error) {
	if s.Cfg.ReadOnly {
		return "", userErr("The queue is read-only here.")
	}
	previous := s.QueueSession()
	now := s.Cfg.Now()
	key := "r" + strconv.FormatInt(now.UnixMilli(), 36)
	if key == previous {
		key = "r" + strconv.FormatInt(now.UnixMilli()+1, 36)
	}
	q := &s.policy.sessions
	q.mu.Lock()
	err := s.saveMark(queueMark{Key: key, At: float64(now.UnixMilli()) / 1000})
	q.mu.Unlock()
	if err != nil {
		return "", err
	}
	s.App.Logger().Info("queue reset", "from", previous, "to", key)
	s.queueChanged()
	return key, nil
}

// queueSessionWatch is how often the session boundary is checked.
const queueSessionWatch = 15 * time.Second

// watchQueueSession publishes the empty queue when a scheduled reset passes.
func (s *Server) watchQueueSession(ctx context.Context) {
	last := s.QueueSession()
	ticker := time.NewTicker(queueSessionWatch)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if now := s.QueueSession(); now != last {
				last = now
				s.queueChanged()
			}
		}
	}
}

// ---- Requests ----------------------------------------------------------------

func policyErr(status int, code, format string, args ...any) error {
	return &PlayerError{Msg: fmt.Sprintf(format, args...), Status: status, Code: code}
}

// checkExplicit refuses an explicit track while explicit tracks are off.
func (s *Server) checkExplicit(track M) error {
	if track["explicit"] == true && !s.Settings.Bool(settings.QueueExplicit) {
		return policyErr(http.StatusForbidden, "explicit_off", "Explicit tracks are switched off.")
	}
	return nil
}

// checkBatch limits how many tracks one request adds.
// maxBatch is the most tracks one request may add, whatever queue.batch
// says: a whole resolved playlist (playlists.MaxTracks).
const maxBatch = 1000

func (s *Server) checkBatch(count int) error {
	// queue.batch 0 means no limit of the instance's own; a request still
	// holds no more than the setting's own maximum.
	limit := s.Settings.Int(settings.QueueBatch)
	if limit <= 0 {
		limit = maxBatch
	}
	if count > limit {
		return policyErr(http.StatusBadRequest, "batch_limit", "Add up to %d %s at a time.", limit, plural(limit, "track"))
	}
	return nil
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// requestKey identifies a track for duplicate checks: the same recording on
// the same source, however it was found.
func requestKey(track M) string {
	uri, service := Str(track, "uri"), ServiceKey(Str(track, "service"))
	if key := likeIdentityKey(uri, service); key != "" {
		return key
	}
	return service + "\x00" + uri
}

// checkQueueLimits runs inside addRequests' transaction, under s.mu, so two
// requests at the limit can't both pass: the per-person limit and duplicates.
func (s *Server) checkQueueLimits(db dbx.Builder, session, person string, tracks []M) error {
	limit := s.Settings.Int(settings.QueuePerPerson)
	duplicates := s.Settings.String(settings.QueueDuplicates)
	if limit == 0 && duplicates == settings.DuplicatesAllow {
		return nil
	}
	var rows []struct {
		Person string `db:"person"`
		Track  string `db:"track"`
	}
	where := `session = {:session} AND played = 0`
	if duplicates != settings.DuplicatesQueue {
		where += ` AND person = {:person}`
	}
	if err := db.NewQuery(`SELECT person, track FROM requests WHERE ` + where).
		Bind(dbx.Params{"session": session, "person": person}).All(&rows); err != nil {
		return err
	}
	mine := 0
	waiting := map[string]bool{}
	for _, row := range rows {
		if row.Person == person {
			mine++
		}
		var track M
		_ = json.Unmarshal([]byte(row.Track), &track)
		waiting[requestKey(track)] = true
	}
	if limit > 0 && mine+len(tracks) > limit {
		if room := limit - mine; room > 0 {
			return policyErr(http.StatusConflict, "request_limit", "You can add %d more %s while yours wait.", room, plural(room, "request"))
		}
		return policyErr(http.StatusConflict, "request_limit", "You have %d %s waiting, the most you can have.", limit, plural(limit, "request"))
	}
	if duplicates == settings.DuplicatesAllow {
		return nil
	}
	for _, track := range tracks {
		key := requestKey(track)
		if waiting[key] {
			if duplicates == settings.DuplicatesQueue {
				return policyErr(http.StatusConflict, "duplicate_request", "“%s” is already in the queue.", Str(track, "title"))
			}
			return policyErr(http.StatusConflict, "duplicate_request", "You already asked for “%s”.", Str(track, "title"))
		}
		waiting[key] = true
	}
	return nil
}

// failExplicit marks waiting explicit requests failed while explicit tracks
// are off, so the scheduler never starts one. It reports whether it changed any.
func (s *Server) failExplicit(queue []Request) ([]Request, error) {
	if s.Settings.Bool(settings.QueueExplicit) {
		return queue, nil
	}
	kept := queue[:0:0]
	for _, r := range queue {
		if r.Track["explicit"] != true {
			kept = append(kept, r)
			continue
		}
		if err := s.exec(`UPDATE requests SET played = -1, error = {:error} WHERE number = {:id} AND played = 0`,
			dbx.Params{"id": r.ID, "error": "Explicit tracks are switched off."}); err != nil {
			return nil, err
		}
	}
	return kept, nil
}

// ---- Playback ----------------------------------------------------------------

// autoplayOn reports whether provider radio may follow the last request.
func (s *Server) autoplayOn() bool { return s.Settings.Bool(settings.PlaybackAutoplay) }

// defaultVibe is the vibe a session starts with, or "" for none.
func (s *Server) defaultVibe() string {
	if !s.Settings.Bool(settings.FeatureVibes) {
		return ""
	}
	name := strings.TrimSpace(s.Settings.String(settings.VibesDefault))
	if strings.EqualFold(name, settings.MixVibe) {
		return s.MixName()
	}
	return name
}

// effectiveVibe is the vibe filling gaps in this queue session, given the
// engine state: the one chosen this session, else the default vibe, unless
// someone switched vibes off for the session or the feature is off.
func (s *Server) effectiveVibe(state M) M {
	if !s.Settings.Bool(settings.FeatureVibes) {
		return nil
	}
	vibe := Obj(state, "vibe")
	session := s.QueueSession()
	if Str(vibe, "session") == session {
		if Bool(vibe, "off") || Str(vibe, "name") == "" {
			return nil
		}
		return vibe
	}
	if name := s.defaultVibe(); name != "" {
		return M{"name": name, "session": session, "recent": []any{}, "artist": "", "by": "", "default": true}
	}
	return nil
}

// restorePosition moves a playing position saved before a restart on by the
// time since it was saved, so completion is judged as if the process had kept
// running; a paused one stays where it was.
func (s *Server) restorePosition(state M) {
	now := s.Wall()
	for _, key := range []string{"current", "autoplay"} {
		item := Obj(state, key)
		at := Num(item, "positionAt")
		if item == nil || at == 0 {
			continue
		}
		delete(item, "positionAt")
		mode := Str(state, "mode")
		playing := (key == "current" && mode == "playing") ||
			(key == "autoplay" && mode == "autoplay" && Str(item, "status") == "playing")
		if !playing || now <= at {
			continue
		}
		seek := Num(item, "seek") + now - at
		if total := Num(item, "duration"); total > 0 {
			seek = math.Min(seek, total)
		}
		item["seek"] = seek
	}
}

// ---- Volume ------------------------------------------------------------------

// MaxVolume is the loudest the player may be set (100 is no cap).
func (s *Server) MaxVolume() int {
	if s.Settings == nil {
		return 100
	}
	if cap := s.Settings.Int(settings.PlaybackMaxVolume); cap > 0 {
		return cap
	}
	return 100
}

// overCap reports a player state louder than the cap that Fair Play can turn down.
func (s *Server) overCap(state M) bool {
	level, ok := strictFloat(state["volume"])
	return ok && level > float64(s.MaxVolume()) && !Bool(state, "disableVolumeControl") && !Bool(state, "mute")
}

// enforceVolume turns the player down to the cap when anything (Volumio's own
// interface, a Spotify Connect app, an unmute, a lowered cap) left it louder.
// It runs in the background: callers hold the playback gate.
func (s *Server) enforceVolume(state M) {
	if s.Cfg.ReadOnly || !s.overCap(state) || !s.policy.capping.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer s.policy.capping.Store(false)
		cap := s.MaxVolume()
		if _, err := s.VolumioCommand("volume", M{"volume": cap}); err != nil {
			s.App.Logger().Warn("volume cap", "error", err)
			return
		}
		s.ForgetPlayerState()
		s.App.Logger().Info("volume capped", "from", state["volume"], "to", cap)
		s.Plays.Volume("", Num(state, "volume"), float64(cap), "cap")
	}()
}

// capVolumeNow checks the player against a new cap.
func (s *Server) capVolumeNow() {
	if s.Cfg.ReadOnly || s.MaxVolume() >= 100 {
		return
	}
	go func() {
		state, err := s.FetchVolumio("getState", nil, 3*time.Second)
		if err == nil {
			s.enforceVolume(state)
		}
	}()
}

// clampVolume is a requested level within the cap.
func (s *Server) clampVolume(level int) int {
	return int(math.Min(float64(level), float64(s.MaxVolume())))
}

// ---- Routes ------------------------------------------------------------------

// playbackRoutes registers the playback policy's own routes.
func (s *Server) playbackRoutes(r *router.Router[*core.RequestEvent]) {
	s.handle(r, http.MethodPost, "/api/queue/reset", access.Need(access.QueueManage), s.post(func(e *core.RequestEvent, body M) (any, error) {
		if _, err := s.ResetQueue(); err != nil {
			return nil, err
		}
		return s.GetQueue()
	}))
}

// playbackSettingsChanged applies a policy change at once: a lower volume cap,
// and the queue (limits, the vibe) as browsers see it.
func (s *Server) playbackSettingsChanged() {
	s.capVolumeNow()
	s.offer("queue")
}
