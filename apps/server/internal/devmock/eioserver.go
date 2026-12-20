package devmock

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/nexdynamic/fair-play/internal/volumio"
)

// sioServer is a small Engine.IO v3 / Socket.IO v2 server (default namespace,
// text events, no acks): polling with text payloads, WebSocket, and the
// polling-to-WebSocket upgrade, like python-socketio 4.x serving EIO=3.
type sioServer struct {
	pingInterval, pingTimeout time.Duration

	mu       sync.Mutex
	sessions map[string]*sioSession
	handlers map[string]func(sid string, data any)
	// connect returns false to refuse a client (HTTP 401 on handshake).
	connect func() bool
	closed  chan struct{}
}

type sioSession struct {
	sid      string
	mu       sync.Mutex
	outbox   []string
	notify   chan struct{} // closed and replaced when outbox changes
	upgraded bool
	closed   bool
	lastSeen time.Time
}

func newSIOServer() *sioServer {
	return &sioServer{
		pingInterval: 25 * time.Second, pingTimeout: 60 * time.Second,
		sessions: map[string]*sioSession{}, handlers: map[string]func(string, any){},
		closed: make(chan struct{}),
	}
}

func (s *sioServer) on(event string, h func(sid string, data any)) { s.handlers[event] = h }

func (q *sioSession) push(packets ...string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	q.outbox = append(q.outbox, packets...)
	close(q.notify)
	q.notify = make(chan struct{})
}

// take waits up to timeout for packets; ok is false once the session closed.
func (q *sioSession) take(ctx context.Context, timeout time.Duration) (packets []string, ok bool) {
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	for {
		q.mu.Lock()
		if len(q.outbox) > 0 {
			packets, q.outbox = q.outbox, nil
			q.mu.Unlock()
			return packets, true
		}
		if q.closed {
			q.mu.Unlock()
			return nil, false
		}
		ch := q.notify
		q.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, true
		case <-deadline.C:
			return nil, true
		}
	}
}

func (s *sioServer) openPacket(sid string) string {
	data, _ := json.Marshal(map[string]any{"sid": sid, "upgrades": []string{"websocket"},
		"pingInterval": s.pingInterval.Milliseconds(), "pingTimeout": s.pingTimeout.Milliseconds()})
	return "0" + string(data)
}

func (s *sioServer) newSession() *sioSession {
	q := &sioSession{sid: randomToken(15), notify: make(chan struct{}), lastSeen: time.Now()}
	s.mu.Lock()
	s.sessions[q.sid] = q
	s.mu.Unlock()
	return q
}

func (s *sioServer) session(sid string) *sioSession {
	s.mu.Lock()
	defer s.mu.Unlock()
	q := s.sessions[sid]
	if q != nil {
		q.mu.Lock()
		q.lastSeen = time.Now()
		q.mu.Unlock()
	}
	return q
}

func (s *sioServer) drop(q *sioSession) {
	s.mu.Lock()
	delete(s.sessions, q.sid)
	s.mu.Unlock()
	q.mu.Lock()
	if !q.closed {
		q.closed = true
		close(q.notify)
		q.notify = make(chan struct{})
	}
	q.mu.Unlock()
}

// emit sends an event to sid, or to every client when sid is "".
func (s *sioServer) emit(event string, data any, sid string) {
	packet, err := volumio.EncodeEvent(event, data)
	if err != nil {
		return
	}
	s.mu.Lock()
	var targets []*sioSession
	for id, q := range s.sessions {
		if sid == "" || id == sid {
			targets = append(targets, q)
		}
	}
	s.mu.Unlock()
	for _, q := range targets {
		q.push("4" + packet)
	}
}

// disconnectAll sends DISCONNECT and closes every session.
func (s *sioServer) disconnectAll() {
	s.mu.Lock()
	var all []*sioSession
	for _, q := range s.sessions {
		all = append(all, q)
	}
	s.mu.Unlock()
	for _, q := range all {
		q.push("41")
		go func(q *sioSession) {
			time.Sleep(200 * time.Millisecond) // let a pending poll deliver it
			s.drop(q)
		}(q)
	}
}

// receive handles one packet from a client; false closes the session.
func (s *sioServer) receive(q *sioSession, p string) bool {
	if p == "" {
		return true
	}
	switch p[0] {
	case '1':
		return false
	case '2':
		q.push("3" + p[1:])
	case '4':
		body := p[1:]
		if body == "" {
			return true
		}
		switch body[0] {
		case '1':
			return false
		case '2':
			rest := strings.TrimLeft(body[1:], "0123456789")
			var args []json.RawMessage
			if json.Unmarshal([]byte(rest), &args) != nil || len(args) == 0 {
				return true
			}
			var name string
			if json.Unmarshal(args[0], &name) != nil {
				return true
			}
			var data any
			if len(args) > 1 {
				_ = json.Unmarshal(args[1], &data)
			}
			if h := s.handlers[name]; h != nil {
				h(q.sid, data)
			}
		}
	}
	return true
}

func (s *sioServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !strings.HasPrefix(r.URL.Path, "/socket.io") {
		http.NotFound(w, r)
		return
	}
	query := r.URL.Query()
	if query.Get("EIO") != "3" {
		http.Error(w, `"Unsupported protocol version"`, http.StatusBadRequest)
		return
	}
	sid := query.Get("sid")
	switch query.Get("transport") {
	case "websocket":
		s.serveWebsocket(w, r, sid)
	case "polling":
		s.servePolling(w, r, sid)
	default:
		http.Error(w, `"Invalid transport"`, http.StatusBadRequest)
	}
}

func writePayload(w http.ResponseWriter, packets []string) {
	body := volumio.EncodePayload(packets...)
	w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	_, _ = io.WriteString(w, body)
}

func (s *sioServer) servePolling(w http.ResponseWriter, r *http.Request, sid string) {
	if sid == "" {
		if r.Method != http.MethodGet {
			http.Error(w, `"Bad request"`, http.StatusBadRequest)
			return
		}
		if s.connect != nil && !s.connect() {
			http.Error(w, `"Unauthorized"`, http.StatusUnauthorized)
			return
		}
		q := s.newSession()
		writePayload(w, []string{s.openPacket(q.sid), "40"})
		return
	}
	q := s.session(sid)
	if q == nil {
		http.Error(w, `"Session is disconnected"`, http.StatusBadRequest)
		return
	}
	if r.Method == http.MethodPost {
		body, err := io.ReadAll(io.LimitReader(r.Body, 16<<20))
		packets, perr := volumio.DecodePayload(string(body))
		if err != nil || perr != nil {
			http.Error(w, `"Bad request"`, http.StatusBadRequest)
			return
		}
		for _, p := range packets {
			if !s.receive(q, p) {
				s.drop(q)
				break
			}
		}
		w.Header().Set("Content-Type", "text/plain; charset=UTF-8")
		_, _ = io.WriteString(w, "ok")
		return
	}
	q.mu.Lock()
	upgraded := q.upgraded
	q.mu.Unlock()
	if upgraded {
		writePayload(w, []string{"6"})
		return
	}
	packets, ok := q.take(r.Context(), s.pingInterval)
	if !ok && len(packets) == 0 {
		writePayload(w, []string{"1"})
		return
	}
	if len(packets) == 0 {
		packets = []string{"6"}
	}
	writePayload(w, packets)
}

func (s *sioServer) serveWebsocket(w http.ResponseWriter, r *http.Request, sid string) {
	var q *sioSession
	if sid != "" {
		if q = s.session(sid); q == nil {
			http.Error(w, `"Session is disconnected"`, http.StatusBadRequest)
			return
		}
	} else if s.connect != nil && !s.connect() {
		http.Error(w, `"Unauthorized"`, http.StatusUnauthorized)
		return
	}
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	conn.SetReadLimit(16 << 20)
	defer conn.CloseNow()
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if q == nil {
		q = s.newSession()
		q.upgraded = true
		if conn.Write(ctx, websocket.MessageText, []byte(s.openPacket(q.sid))) != nil ||
			conn.Write(ctx, websocket.MessageText, []byte("40")) != nil {
			s.drop(q)
			return
		}
	} else {
		// Upgrade: 2probe -> 3probe, release the pending poll, wait for 5.
		_, data, err := conn.Read(ctx)
		if err != nil || string(data) != "2probe" {
			return
		}
		if conn.Write(ctx, websocket.MessageText, []byte("3probe")) != nil {
			return
		}
		q.push("6")
		_, data, err = conn.Read(ctx)
		if err != nil || string(data) != "5" {
			return
		}
		q.mu.Lock()
		q.upgraded = true
		q.mu.Unlock()
	}
	defer s.drop(q)
	go func() {
		defer cancel()
		for {
			packets, ok := q.take(ctx, time.Hour)
			for _, p := range packets {
				if p == "6" {
					continue
				}
				if conn.Write(ctx, websocket.MessageText, []byte(p)) != nil {
					return
				}
			}
			if !ok || ctx.Err() != nil {
				conn.Close(websocket.StatusNormalClosure, "")
				return
			}
		}
	}()
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		q.mu.Lock()
		q.lastSeen = time.Now()
		q.mu.Unlock()
		if !s.receive(q, string(data)) {
			return
		}
	}
}

// reap closes sessions that stopped pinging.
func (s *sioServer) reap() {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-s.closed:
			return
		case <-ticker.C:
		}
		limit := s.pingInterval + s.pingTimeout
		s.mu.Lock()
		var stale []*sioSession
		for _, q := range s.sessions {
			q.mu.Lock()
			if time.Since(q.lastSeen) > limit {
				stale = append(stale, q)
			}
			q.mu.Unlock()
		}
		s.mu.Unlock()
		for _, q := range stale {
			s.drop(q)
		}
	}
}
