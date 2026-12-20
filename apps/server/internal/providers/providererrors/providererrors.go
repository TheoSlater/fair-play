// Package providererrors is the read-only fallback for provider failures that
// Volumio only writes to its journal. It is a port of provider_errors.py.
//
// Exported API:
//
//	func Message(text, service string) string   // "" where Python returned None
//	type Transport interface{ ProviderFailure(uri, service, reason string, started, received float64) }
//	type ProviderJournal; func NewProviderJournal(t Transport) *ProviderJournal
//	ProviderJournal.Open func() (io.ReadCloser, error)   // injectable journal source
//	func (*ProviderJournal) Accept(record map[string]any)
//	func (*ProviderJournal) Start() bool
//	func (*ProviderJournal) Close()
//	var JournalArgs []string
//	func OpenJournalctl() (io.ReadCloser, error)   // the default Open
//
// Times passed to ProviderFailure are seconds on the journal's monotonic
// clock (__MONOTONIC_TIMESTAMP / 1e6), i.e. CLOCK_MONOTONIC, which is what
// Python's time.monotonic() reads on Linux.
package providererrors

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/nexdynamic/fair-play/internal/providers/internal/pycompat"
)

// SpotifyNoSession identifies the plugin’s explicit abort for a missing playback session.
const SpotifyNoSession = "Spotify has no active playback session."

var (
	userMessage = regexp.MustCompile(`"userMessage"` + pycompat.S + `*:` + pycompat.S + `*("(?:[^"\\]|\\.)*")`)
	tidalPrefix = regexp.MustCompile(`^.*?Could not get TIDAL Stream URL:` + pycompat.S + `*`)
	streamURL   = regexp.MustCompile(`https?://` + pycompat.NotS + `+`)
	secret      = regexp.MustCompile(`(?i)(token|authorization|cookie|password|secret)[` + pycompat.SpaceClass + `=:]+[^` + pycompat.SpaceClass + `,;]+`)
	control     = regexp.MustCompile(`[\x00-\x1f\x7f]`)
	httpCode    = regexp.MustCompile(`(?:got` + pycompat.S + `+|"status"` + pycompat.S + `*:` + pycompat.S + `*)([45][0-9][0-9])`)
	queuedItem  = regexp.MustCompile(`Adding Item to queue:` + pycompat.S + `*(` + pycompat.NotS + `+)`)
)

// Message keeps the provider's useful explanation, never its signed stream
// URL or token. It returns "" where the Python returned None.
func Message(text, service string) string {
	if pycompat.Len(text) > 16000 {
		return ""
	}
	var reason string
	if m := userMessage.FindStringSubmatch(text); m != nil {
		if err := json.Unmarshal([]byte(m[1]), &reason); err != nil {
			return ""
		}
	} else {
		reason = tidalPrefix.ReplaceAllString(text, "")
	}
	reason = streamURL.ReplaceAllString(reason, "[stream URL]")
	reason = secret.ReplaceAllString(reason, "${1}=[redacted]")
	reason = pycompat.Trunc(pycompat.Strip(control.ReplaceAllString(reason, " ")), 400)
	if reason == "" {
		return ""
	}
	out := service + ": " + reason
	if m := httpCode.FindStringSubmatch(text); m != nil {
		out += " (HTTP " + m[1] + ")"
	}
	return out
}

// Transport receives correlated provider failures (the Volumio client).
type Transport interface {
	ProviderFailure(uri, service, reason string, started, received float64)
}

// JournalArgs is the journalctl invocation the journal follows.
var JournalArgs = []string{"journalctl", "--follow", "--lines=0", "--unit=volumio.service", "--output=json", "--no-pager"}

// ProviderJournal follows Volumio's journal. No historical replay: it requires
// an exact queued URI within this attempt.
type ProviderJournal struct {
	transport Transport
	// Open starts the journal stream; closing the stream must stop its source.
	// Defaults to OpenJournalctl; tests inject a reader.
	Open func() (io.ReadCloser, error)

	mu       sync.Mutex
	stream   io.ReadCloser
	done     chan struct{}
	closed   bool
	queued   string
	queuedAt float64
	hasQueue bool
}

// NewProviderJournal returns a journal reporting to t.
func NewProviderJournal(t Transport) *ProviderJournal {
	return &ProviderJournal{transport: t, Open: OpenJournalctl}
}

// Accept handles one decoded journal record.
func (j *ProviderJournal) Accept(record map[string]any) {
	if record == nil || record["_SYSTEMD_UNIT"] != "volumio.service" {
		return
	}
	text, ok := record["MESSAGE"].(string)
	if !ok || pycompat.Len(text) > 16000 {
		return
	}
	raw, present := record["__MONOTONIC_TIMESTAMP"]
	if !present {
		return
	}
	micros, err := pycompat.Int(raw)
	if err != nil {
		return
	}
	at := float64(micros) / 1_000_000
	j.mu.Lock()
	if m := queuedItem.FindStringSubmatch(text); m != nil {
		j.queued, j.queuedAt, j.hasQueue = m[1], at, true
		j.mu.Unlock()
		return
	}
	uri, queuedAt, hasQueue := j.queued, j.queuedAt, j.hasQueue
	j.mu.Unlock()
	if !hasQueue || at < queuedAt || at-queuedAt > 40 {
		return
	}
	switch {
	case strings.HasPrefix(uri, "tidal://song/") && strings.Contains(text, "Could not get TIDAL Stream URL:"):
		j.transport.ProviderFailure(uri, "tidal", Message(text, "TIDAL"), queuedAt, at)
	case strings.HasPrefix(uri, "spotify:track:") && strings.HasSuffix(text, "Aborting Spotify playback: go-librespot has no active session"):
		j.transport.ProviderFailure(uri, "spop", SpotifyNoSession, queuedAt, at)
	}
}

// Start opens the journal and follows it in the background. It returns false
// when the journal cannot be opened.
func (j *ProviderJournal) Start() bool {
	stream, err := j.Open()
	if err != nil {
		return false
	}
	done := make(chan struct{})
	j.mu.Lock()
	j.stream, j.done = stream, done
	j.mu.Unlock()
	go j.run(stream, done)
	return true
}

const maxLine = 65536

func (j *ProviderJournal) isClosed() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.closed
}

func (j *ProviderJournal) run(stream io.Reader, done chan struct{}) {
	defer close(done)
	reader := bufio.NewReader(stream)
	for !j.isClosed() {
		raw, err := readLine(reader, maxLine+1)
		if len(raw) == 0 {
			return
		}
		if len(raw) > maxLine {
			// Skip the rest of an oversized line.
			for len(raw) > 0 && raw[len(raw)-1] != '\n' {
				raw, _ = readLine(reader, maxLine+1)
			}
			continue
		}
		var record any
		if json.Unmarshal(raw, &record) == nil {
			if m, ok := record.(map[string]any); ok {
				j.Accept(m)
			}
		}
		if err != nil {
			return
		}
	}
}

// readLine is Python's readline(limit): up to limit bytes, ending at "\n".
func readLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for len(line) < limit {
		b, err := r.ReadByte()
		if err != nil {
			return line, err
		}
		line = append(line, b)
		if b == '\n' {
			break
		}
	}
	return line, nil
}

// Close stops following the journal and waits up to 2 s for the reader.
func (j *ProviderJournal) Close() {
	j.mu.Lock()
	j.closed = true
	stream, done := j.stream, j.done
	j.mu.Unlock()
	if stream == nil {
		return
	}
	_ = stream.Close()
	if done != nil {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
}

// OpenJournalctl runs JournalArgs. Closing the returned stream terminates
// journalctl (SIGTERM, then SIGKILL after 2 s) and releases its pipe.
func OpenJournalctl() (io.ReadCloser, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(JournalArgs[0], JournalArgs[1:]...)
	cmd.Stdout = w // stderr stays discarded (nil), as subprocess.DEVNULL
	if err := cmd.Start(); err != nil {
		r.Close()
		w.Close()
		return nil, err
	}
	w.Close() // the child holds the write end now
	p := &process{cmd: cmd, stdout: r, exited: make(chan struct{})}
	go func() {
		_ = cmd.Wait() // does not touch r, so no buffered output is lost
		close(p.exited)
	}()
	return p, nil
}

type process struct {
	cmd    *exec.Cmd
	stdout io.ReadCloser
	exited chan struct{}
	once   sync.Once
}

func (p *process) Read(b []byte) (int, error) { return p.stdout.Read(b) }

var errExited = errors.New("journalctl did not exit")

func (p *process) Close() error {
	var result error
	p.once.Do(func() {
		defer p.stdout.Close()
		select {
		case <-p.exited:
			return
		default:
		}
		_ = p.cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-p.exited:
			return
		case <-time.After(2 * time.Second):
		}
		_ = p.cmd.Process.Kill()
		select {
		case <-p.exited:
		case <-time.After(2 * time.Second):
			result = errExited
		}
	})
	return result
}
