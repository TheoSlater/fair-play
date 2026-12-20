package jukebox

// Track Record: the office's story over a stretch of days, told as a deck of
// cards. It runs in three stages, each a plain function of the last:
//
//  1. loadLedger reads everything the play log knows about the range in a
//     handful of queries (plays, events, likes, library additions, names),
//     plus what it needs from before the range to tell new from familiar
//     (when each artist was first heard, when each track last played).
//  2. Detectors (one per card kind, in record_insights.go) each look for one
//     kind of story in the ledger: a peak hour, a comeback, two people with
//     the same taste, a coincidence. A detector returns nothing when the data
//     can't carry its story, or a card with the numbers behind it and the
//     baselines that make them mean something (the typical day beside the
//     busiest, the runner-up beside the winner), scored 0..1 by how striking
//     it is.
//  3. buildDeck keeps the cards in story order (chapters, then a fixed order
//     inside each) and drops the weakest when a short range can't fill a
//     whole story.
//
// The words are the browser's: a card carries numbers, names and tracks, and
// the web app phrases them, choosing among variants by the deck's seed so the
// same range always reads the same and the next one reads differently.

import (
	"encoding/json"
	"hash/fnv"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// The longest range a story covers: a year, with room for a leap day.
const recordMaxDays = 366

type ledgerPlay struct {
	ID         string  `db:"id"`
	StartedAt  float64 `db:"startedAt"`
	EndedAt    float64 `db:"endedAt"`
	Listened   float64 `db:"listened"`
	Duration   float64 `db:"duration"`
	TrackKey   string  `db:"trackKey"`
	TrackJSON  string  `db:"track"`
	GenresJSON string  `db:"genres"`
	Origin     string  `db:"origin"`
	Person     string  `db:"person"`
	Vibe       string  `db:"vibe"`
	VibeBy     string  `db:"vibeBy"`
	Ending     string  `db:"ending"`
	EndedBy    string  `db:"endedBy"`
	PeakVolume float64 `db:"peakVolume"`
	// Rebuilt from requests made before the log existed: start is when it was requested.
	Estimated bool `db:"estimated"`

	track  M
	genres []string
	at     time.Time
	day    string
	artist string // lower-cased, for grouping
	key    string // trackKey, or title and artist when there is none
}

type ledgerEvent struct {
	At       float64 `db:"at"`
	Kind     string  `db:"kind"`
	Person   string  `db:"person"`
	Play     string  `db:"play"`
	DataJSON string  `db:"data"`
	data     M
}

type ledgerLike struct {
	TrackKey string  `db:"trackKey"`
	Person   string  `db:"person"`
	VotedAt  float64 `db:"votedAt"`
}

type ledger struct {
	from, to time.Time // to is exclusive
	days     int
	viewer   string
	all      []*ledgerPlay // every play in the range, failed ones too
	played   []*ledgerPlay // the ones that played
	events   []ledgerEvent
	likes    []ledgerLike
	added    []struct {
		AddedBy string  `db:"addedBy"`
		AddedAt float64 `db:"addedAt"`
	}
	libraryBefore int
	names         map[string]string
	// From before the range: when each artist was first heard, when each track
	// last played, and whether anything had played at all.
	artistFirst map[string]float64
	trackLast   map[string]float64
	history     bool
	officeFirst string         // the key of the first track the room ever played
	zone        *time.Location // the instance's clock
	// Artwork from the library, for plays logged without any.
	libraryArt map[string]string
}

// RecordCard is one card of the story.
type RecordCard struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Chapter string  `json:"chapter"`
	Score   float64 `json:"score"`
	Data    M       `json:"data"`
}

// record serves GET /api/record?from=2026-11-01&to=2026-11-30: the story of
// those days (inclusive, office time). People in the office see everyone's
// names, as the story is about the office; the viewer gets their own chapter.
func (s *Server) record(e *core.RequestEvent) (any, error) {
	if e.Auth == nil || e.Auth.Collection().Name != People {
		return nil, errJoinFirst
	}
	from, to, err := recordRange(e.Request.URL.Query().Get("from"), e.Request.URL.Query().Get("to"), s.Cfg.Now(), s.Zone())
	if err != nil {
		return nil, err
	}
	l, err := s.loadLedger(from, to, e.Auth.Id)
	if err != nil {
		return nil, err
	}
	return s.buildDeck(l), nil
}

// recordRange reads an inclusive range of office days; both default to today.
func recordRange(fromText, toText string, now time.Time, zone *time.Location) (time.Time, time.Time, error) {
	today := now.In(zone)
	day := func(text string) (time.Time, error) {
		if text == "" {
			return time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, zone), nil
		}
		parsed, err := time.ParseInLocation("2006-01-02", text, zone)
		if err != nil {
			return time.Time{}, &UserError{Msg: "Dates look like 2026-11-30."}
		}
		return parsed, nil
	}
	from, err := day(fromText)
	if err != nil {
		return from, from, err
	}
	last, err := day(toText)
	if err != nil {
		return from, from, err
	}
	if last.Before(from) {
		return from, from, &UserError{Msg: "The range ends before it starts."}
	}
	to := last.AddDate(0, 0, 1)
	if dayCount(from, to) > recordMaxDays {
		return from, from, &UserError{Msg: "A story covers a year at most."}
	}
	return from, to, nil
}

// dayCount counts calendar days, so clock changes don't shave one off.
func dayCount(from, to time.Time) int {
	a := time.Date(from.Year(), from.Month(), from.Day(), 12, 0, 0, 0, time.UTC)
	b := time.Date(to.Year(), to.Month(), to.Day(), 12, 0, 0, 0, time.UTC)
	return int(math.Round(b.Sub(a).Hours() / 24))
}

func (s *Server) loadLedger(from, to time.Time, viewer string) (*ledger, error) {
	l := &ledger{zone: s.Zone(), from: from, to: to, days: dayCount(from, to), viewer: viewer, names: map[string]string{},
		artistFirst: map[string]float64{}, trackLast: map[string]float64{}, libraryArt: map[string]string{}}
	db := s.db()
	span := dbx.Params{"from": float64(from.Unix()), "to": float64(to.Unix())}

	if err := db.NewQuery(`SELECT id, startedAt, endedAt, listened, duration, trackKey, track, genres, origin, person,
		vibe, vibeBy, ending, endedBy, peakVolume, estimated FROM plays
		WHERE startedAt >= {:from} AND startedAt < {:to} ORDER BY startedAt`).Bind(span).All(&l.all); err != nil {
		return nil, err
	}
	for _, p := range l.all {
		p.track = M{}
		_ = json.Unmarshal([]byte(p.TrackJSON), &p.track)
		_ = json.Unmarshal([]byte(p.GenresJSON), &p.genres)
		p.at = time.Unix(int64(p.StartedAt), 0).In(l.zone)
		p.day = p.at.Format("2006-01-02")
		p.artist = strings.ToLower(strings.TrimSpace(Str(p.track, "artist")))
		p.key = p.TrackKey
		if p.key == "" {
			p.key = strings.ToLower(Str(p.track, "title") + "\x00" + p.artist)
		}
		if p.Ending != "failed" {
			l.played = append(l.played, p)
		}
	}

	if err := db.NewQuery(`SELECT at, kind, person, play, data FROM play_events
		WHERE at >= {:from} AND at < {:to} ORDER BY at`).Bind(span).All(&l.events); err != nil {
		return nil, err
	}
	for i := range l.events {
		l.events[i].data = M{}
		_ = json.Unmarshal([]byte(l.events[i].DataJSON), &l.events[i].data)
	}
	if err := db.NewQuery(`SELECT trackKey, person, votedAt FROM track_likes
		WHERE votedAt >= {:from} AND votedAt < {:to}`).Bind(span).All(&l.likes); err != nil {
		return nil, err
	}
	if err := db.NewQuery(`SELECT addedBy, addedAt FROM library_tracks
		WHERE addedAt >= {:from} AND addedAt < {:to} AND removed = 0 ORDER BY addedAt`).Bind(span).All(&l.added); err != nil {
		return nil, err
	}
	var before struct {
		N int `db:"n"`
	}
	_ = db.NewQuery(`SELECT count(*) AS n FROM library_tracks WHERE addedAt < {:from} AND removed = 0`).Bind(span).One(&before)
	l.libraryBefore = before.N

	var people []struct {
		ID   string `db:"id"`
		Name string `db:"name"`
	}
	if err := db.NewQuery(`SELECT id, name FROM people`).All(&people); err != nil {
		return nil, err
	}
	for _, p := range people {
		l.names[p.ID] = p.Name
	}

	var firsts []struct {
		Artist string  `db:"artist"`
		At     float64 `db:"at"`
	}
	if err := db.NewQuery(`SELECT lower(trim(json_extract(track, '$.artist'))) AS artist, min(startedAt) AS at FROM plays
		WHERE ending <> 'failed' AND startedAt < {:to} GROUP BY 1`).Bind(span).All(&firsts); err != nil {
		return nil, err
	}
	for _, f := range firsts {
		l.artistFirst[f.Artist] = f.At
	}
	var lasts []struct {
		Key string  `db:"trackKey"`
		At  float64 `db:"at"`
	}
	if err := db.NewQuery(`SELECT trackKey, max(startedAt) AS at FROM plays
		WHERE ending <> 'failed' AND startedAt < {:from} AND trackKey <> '' GROUP BY trackKey`).Bind(span).All(&lasts); err != nil {
		return nil, err
	}
	for _, t := range lasts {
		l.trackLast[t.Key] = t.At
	}
	l.history = len(lasts) > 0
	var first struct {
		Key string `db:"trackKey"`
	}
	_ = db.NewQuery(`SELECT trackKey FROM plays WHERE ending <> 'failed' ORDER BY startedAt LIMIT 1`).One(&first)
	l.officeFirst = first.Key

	var arts []struct {
		Key string `db:"trackKey"`
		Art string `db:"art"`
	}
	if err := db.NewQuery(`SELECT trackKey, coalesce(nullif(json_extract(track, '$.albumart'), ''), json_extract(track, '$.art'), '') AS art
		FROM library_tracks WHERE removed = 0`).All(&arts); err != nil {
		return nil, err
	}
	l.libraryArt = map[string]string{}
	for _, a := range arts {
		if a.Art != "" {
			l.libraryArt[a.Key] = a.Art
		}
	}
	for _, p := range l.all {
		if Str(p.track, "art") == "" && l.libraryArt[p.TrackKey] != "" {
			p.track["art"] = l.libraryArt[p.TrackKey]
		}
	}
	return l, nil
}

// ── Helpers shared by the detectors ────────────────────────────────────────

func (l *ledger) name(id string) string {
	if name := l.names[id]; name != "" {
		return name
	}
	return "Someone"
}

// trackRef is how a card names a track.
func (s *Server) trackRef(p *ledgerPlay) M {
	return M{"title": Str(p.track, "title"), "artist": Str(p.track, "artist"), "art": s.artOf(p.track)}
}

func (l *ledger) heard() float64 {
	sum := 0.0
	for _, p := range l.played {
		sum += p.Listened
	}
	return sum
}

// requests are the plays somebody asked for.
func (l *ledger) requests() []*ledgerPlay {
	var out []*ledgerPlay
	for _, p := range l.played {
		if p.Origin == "request" && p.Person != "" {
			out = append(out, p)
		}
	}
	return out
}

type counted struct {
	key   string
	n     float64
	first *ledgerPlay // the first play counted, for a name and artwork
}

// tally counts plays by a key, largest first, ties by first appearance.
func tally(plays []*ledgerPlay, key func(*ledgerPlay) string, weight func(*ledgerPlay) float64) []counted {
	index := map[string]int{}
	var out []counted
	for _, p := range plays {
		k := key(p)
		if k == "" {
			continue
		}
		w := 1.0
		if weight != nil {
			w = weight(p)
		}
		i, ok := index[k]
		if !ok {
			i = len(out)
			index[k] = i
			out = append(out, counted{key: k, first: p})
		}
		out[i].n += w
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].n > out[j].n })
	return out
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// officeHours is the slice of the day the office keeps, widened to take in
// anything played outside it.
func officeHours(hours []float64) (int, int) {
	from, to := 8, 17
	for h, n := range hours {
		if n > 0 {
			from = min(from, h)
			to = max(to, h)
		}
	}
	return from, to
}

func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 1 {
		return sorted[mid]
	}
	return (sorted[mid-1] + sorted[mid]) / 2
}

// overlap is how much of the smaller of two sets the larger shares: two
// people match when the one with narrower taste is covered by the other's.
func overlap(a, b map[string]bool) (float64, int) {
	shared := 0
	for k := range a {
		if b[k] {
			shared++
		}
	}
	smaller := min(len(a), len(b))
	if smaller == 0 {
		return 0, 0
	}
	return float64(shared) / float64(smaller), shared
}

// ── The deck ───────────────────────────────────────────────────────────────

// The chapters in story order.
var recordChapters = []string{"office", "music", "clock", "speakers", "people", "you", "wrap"}

type detector struct {
	kind, chapter string
	find          func(s *Server, l *ledger) *RecordCard
	// Kept whatever its score: the frame of the story.
	always bool
}

// The most cards a story runs to, and how many a single day can carry.
const (
	recordMaxCards = 32
	recordDayCards = 14
	recordMinScore = 0.15
)

func (s *Server) buildDeck(l *ledger) M {
	h := fnv.New32a()
	_, _ = h.Write([]byte(l.from.Format("2006-01-02") + l.to.Format("2006-01-02")))
	seed := h.Sum32()

	var cards []RecordCard
	if len(l.played) == 0 {
		cards = append(cards, *s.coverCard(l), RecordCard{ID: "quiet", Kind: "quiet", Chapter: "office", Score: 1,
			Data: M{"failed": len(l.all)}})
	} else {
		var optional []RecordCard
		for _, d := range detectors {
			card := d.find(s, l)
			if card == nil {
				continue
			}
			card.ID, card.Kind, card.Chapter = d.kind, d.kind, d.chapter
			card.Score = math.Round(clamp01(card.Score)*100) / 100
			if d.always {
				card.Score = 1
			} else if card.Score < recordMinScore {
				continue
			}
			optional = append(optional, *card)
		}
		limit := recordMaxCards
		if l.days <= 1 {
			limit = recordDayCards
		}
		cards = trimDeck(optional, limit)
	}

	chapters := []string{}
	for _, chapter := range recordChapters {
		for _, card := range cards {
			if card.Chapter == chapter {
				chapters = append(chapters, chapter)
				break
			}
		}
	}
	return M{
		"from": l.from.Format("2006-01-02"), "to": l.to.AddDate(0, 0, -1).Format("2006-01-02"),
		"days": l.days, "seed": seed, "chapters": chapters, "cards": cards,
	}
}

// trimDeck drops the lowest-scoring cards past the limit, keeping story order.
func trimDeck(cards []RecordCard, limit int) []RecordCard {
	if len(cards) <= limit {
		return cards
	}
	scores := make([]float64, len(cards))
	for i, card := range cards {
		scores[i] = card.Score
	}
	sort.Sort(sort.Reverse(sort.Float64Slice(scores)))
	cut := scores[limit-1]
	keep := make([]RecordCard, 0, limit)
	// Cards above the cut first, then ties in order until the deck is full.
	room := limit
	for _, card := range cards {
		if card.Score > cut {
			room--
		}
	}
	for _, card := range cards {
		if card.Score > cut || (card.Score == cut && room > 0) {
			if card.Score == cut {
				room--
			}
			keep = append(keep, card)
		}
	}
	return keep
}
