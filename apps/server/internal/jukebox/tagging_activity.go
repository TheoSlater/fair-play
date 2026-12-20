package jukebox

import (
	"sync"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/discogs"
	"github.com/nexdynamic/fair-play/internal/providers/listenbrainz"
)

type taggingStep struct {
	Stage     string  `json:"stage"`
	Provider  string  `json:"provider,omitempty"`
	Request   string  `json:"request,omitempty"`
	Message   string  `json:"message,omitempty"`
	Status    int     `json:"status,omitempty"`
	UpdatedAt float64 `json:"updatedAt"`
	WaitUntil float64 `json:"waitUntil,omitempty"`
}

type taggingTrack struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Album  string `json:"album"`
	// Batch is the number of tracks in a ListenBrainz batch (0 for one track).
	Batch int `json:"batch,omitempty"`
	taggingStep
}

type taggingActivity struct {
	Current      *taggingTrack   `json:"current"`
	Last         *taggingTrack   `json:"last"`
	Quota        *discogs.Quota  `json:"quota"`
	ListenBrainz *brainzActivity `json:"listenBrainz"`
}

// brainzActivity is ListenBrainz's public state: batch progress, the rate-limit
// window and the latest error. The token is never part of it.
type brainzActivity struct {
	Stage     string       `json:"stage"`
	Request   string       `json:"request,omitempty"`
	Status    int          `json:"status,omitempty"`
	WaitUntil float64      `json:"waitUntil,omitempty"`
	Quota     *brainzQuota `json:"quota"`
	Batch     *brainzBatch `json:"batch"`
	Totals    brainzCounts `json:"totals"`
	Error     string       `json:"error,omitempty"`
	ErrorAt   float64      `json:"errorAt,omitempty"`
}

type brainzQuota struct {
	Limit     int     `json:"limit"`
	Remaining int     `json:"remaining"`
	ResetAt   float64 `json:"resetAt,omitempty"`
}

// brainzCounts are match results. Recording, ReleaseGroup and Artist say which
// level of evidence tagged each track.
type brainzCounts struct {
	Batches      int `json:"batches"`
	Size         int `json:"size"`
	Matched      int `json:"matched"`
	Reused       int `json:"reused"`
	Searched     int `json:"searched"`
	Rejected     int `json:"rejected"`
	Unmatched    int `json:"unmatched"`
	Tagged       int `json:"tagged"`
	Recording    int `json:"recording"`
	ReleaseGroup int `json:"releaseGroup"`
	Artist       int `json:"artist"`
}

type brainzBatch struct {
	brainzCounts
	StartedAt  float64           `json:"startedAt"`
	FinishedAt float64           `json:"finishedAt,omitempty"`
	Rejections []brainzRejection `json:"rejections"`
}

type brainzRejection struct {
	Title  string `json:"title"`
	Artist string `json:"artist"`
	Found  string `json:"found"`
}

type taggingMonitor struct {
	mu       sync.Mutex
	activity taggingActivity
}

func (s *Server) startTagging(track M) {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	s.tagging.activity.Current = &taggingTrack{
		Title: Str(track, "title"), Artist: Str(track, "artist"), Album: Str(track, "album"),
		taggingStep: taggingStep{Stage: "preparing", UpdatedAt: s.Wall()},
	}
}

func (s *Server) showTagging(step taggingStep) {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	s.setTaggingStep(step)
}

// Caller holds tagging.mu. Replace the snapshot so concurrent HTTP encoders
// can keep reading the previous pointer without copying or locking.
func (s *Server) setTaggingStep(step taggingStep) {
	if current := s.tagging.activity.Current; current != nil {
		step.UpdatedAt = s.Wall()
		next := *current
		next.taggingStep = step
		s.tagging.activity.Current = &next
	}
}

func (s *Server) showDiscogs(activity discogs.Activity) {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	s.tagging.activity.Quota = activity.Quota
	step := taggingStep{Stage: activity.Stage, Provider: "Discogs", Request: activity.Request, Status: activity.Status}
	if !activity.Until.IsZero() {
		step.WaitUntil = s.Wall() + time.Until(activity.Until).Seconds()
	}
	s.setTaggingStep(step)
}

// updateBrainz replaces the ListenBrainz snapshot. Caller holds tagging.mu.
func (s *Server) updateBrainz(change func(*brainzActivity)) {
	if s.tagging.activity.ListenBrainz == nil {
		return
	}
	next := *s.tagging.activity.ListenBrainz
	change(&next)
	s.tagging.activity.ListenBrainz = &next
}

func (s *Server) startBrainzBatch(batch *brainzBatch) {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	s.tagging.activity.Current = &taggingTrack{Batch: batch.Size,
		taggingStep: taggingStep{Stage: "preparing", Provider: "ListenBrainz", UpdatedAt: s.Wall()}}
	snapshot := *batch
	s.updateBrainz(func(state *brainzActivity) {
		state.Stage, state.Request, state.Status, state.WaitUntil, state.Batch = "preparing", "", 0, 0, &snapshot
	})
}

func (s *Server) showBrainz(activity listenbrainz.Activity) {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	step := taggingStep{Stage: activity.Stage, Provider: "ListenBrainz", Request: activity.Request, Status: activity.Status}
	if !activity.Until.IsZero() {
		step.WaitUntil = s.Wall() + time.Until(activity.Until).Seconds()
	}
	s.setTaggingStep(step)
	s.updateBrainz(func(state *brainzActivity) {
		state.Stage, state.Request, state.Status, state.WaitUntil = step.Stage, step.Request, step.Status, step.WaitUntil
		if quota := activity.Quota; quota != nil {
			state.Quota = &brainzQuota{Limit: quota.Limit, Remaining: quota.Remaining}
			if !quota.ResetAt.IsZero() {
				state.Quota.ResetAt = s.Wall() + time.Until(quota.ResetAt).Seconds()
			}
		}
	})
}

func (s *Server) finishBrainzBatch(batch *brainzBatch, stage, message string) {
	s.tagging.mu.Lock()
	if current := s.tagging.activity.Current; current != nil {
		next := *current
		next.Stage, next.Message, next.UpdatedAt = stage, message, s.Wall()
		s.tagging.activity.Last = &next
		s.tagging.activity.Current = nil
	}
	snapshot := *batch
	s.updateBrainz(func(state *brainzActivity) {
		state.Stage, state.Request, state.WaitUntil, state.Batch = stage, "", 0, &snapshot
		switch stage {
		case "retry", "error":
			state.Error, state.ErrorAt = message, s.Wall()
		case "tagged", "no_match":
			state.Error, state.ErrorAt = "", 0
			totals := &state.Totals
			totals.Batches++
			totals.Size += batch.Size
			totals.Matched += batch.Matched
			totals.Reused += batch.Reused
			totals.Searched += batch.Searched
			totals.Rejected += batch.Rejected
			totals.Unmatched += batch.Unmatched
			totals.Tagged += batch.Tagged
			totals.Recording += batch.Recording
			totals.ReleaseGroup += batch.ReleaseGroup
			totals.Artist += batch.Artist
		}
	})
	s.tagging.mu.Unlock()
}

func (s *Server) finishTagging(stage, message string) {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	if current := s.tagging.activity.Current; current != nil {
		next := *current
		next.Stage, next.Message, next.UpdatedAt = stage, message, s.Wall()
		s.tagging.activity.Last = &next
		s.tagging.activity.Current = nil
	}
}

func (s *Server) taggingSnapshot() taggingActivity {
	s.tagging.mu.Lock()
	defer s.tagging.mu.Unlock()
	return s.tagging.activity
}
