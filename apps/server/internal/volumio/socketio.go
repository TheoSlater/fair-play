package volumio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/coder/websocket"
)

// SocketOptions configures a SocketIO client.
type SocketOptions struct {
	// RequestTimeout bounds the handshake, POSTs and the Socket.IO connect
	// (python-socketio's request_timeout). Default 5s.
	RequestTimeout time.Duration
	// HTTPClient is used for polling requests and the WebSocket dial.
	HTTPClient *http.Client
	// Path is the Engine.IO path, default "socket.io".
	Path string
}

// SocketIO is a minimal Socket.IO v2 (protocol 4) client over Engine.IO v3,
// as Volumio's socket.io 2.x server speaks it: the "websocket" transport
// (direct), the "polling" transport (XHR long-polling with text payloads,
// b64=1), and polling-to-websocket upgrade when both are allowed. Only the
// default namespace, text events and no acks — what Fair Play uses. It never
// reconnects by itself.
//
// All handlers run on one goroutine in arrival order ("connect" included),
// so pushState callbacks cannot be reordered.
type SocketIO struct {
	opts SocketOptions

	mu        sync.Mutex
	handlers  map[string]func(any)
	session   *eioSession
	connected bool
}

// NewSocketIO returns an unconnected client.
func NewSocketIO(opts SocketOptions) *SocketIO {
	if opts.RequestTimeout <= 0 {
		opts.RequestTimeout = 5 * time.Second
	}
	if opts.HTTPClient == nil {
		opts.HTTPClient = &http.Client{}
	}
	if opts.Path == "" {
		opts.Path = "socket.io"
	}
	return &SocketIO{opts: opts, handlers: map[string]func(any){}}
}

// On registers the handler for event, replacing any earlier one.
func (s *SocketIO) On(event string, handler func(data any)) {
	s.mu.Lock()
	s.handlers[event] = handler
	s.mu.Unlock()
}

// Connected reports whether the Socket.IO namespace is connected.
func (s *SocketIO) Connected() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connected
}

func (s *SocketIO) trigger(event string, data any) {
	s.mu.Lock()
	h := s.handlers[event]
	s.mu.Unlock()
	if h != nil {
		h(data)
	}
}

// ErrConnection is returned (wrapped) when a connection cannot be made.
var ErrConnection = errors.New("socket.io connection failed")

type eioOpen struct {
	SID          string   `json:"sid"`
	Upgrades     []string `json:"upgrades"`
	PingInterval int      `json:"pingInterval"`
	PingTimeout  int      `json:"pingTimeout"`
}

type eioSession struct {
	s       *SocketIO
	base    *url.URL // http(s) URL of the Engine.IO endpoint, without query
	open    eioOpen
	ctx     context.Context
	cancel  context.CancelFunc
	sendMu  sync.Mutex
	ws      *websocket.Conn // nil while polling
	pong    atomic.Bool
	ready   chan error // socket.io CONNECT outcome
	readyMu sync.Once
	ended   atomic.Bool
	// sioConnected is set when the namespace CONNECT is dispatched.
	sioConnected atomic.Bool
}

// Connect performs the Engine.IO handshake on transports[0] and returns once
// the Socket.IO namespace is connected and the "connect" handler has run.
func (s *SocketIO) Connect(rawURL string, transports []string) error {
	s.mu.Lock()
	if s.session != nil {
		s.mu.Unlock()
		return fmt.Errorf("%w: already connected", ErrConnection)
	}
	s.mu.Unlock()
	if len(transports) == 0 {
		transports = []string{"polling", "websocket"}
	}
	for _, t := range transports {
		if t != "polling" && t != "websocket" {
			return fmt.Errorf("%w: invalid transport %q", ErrConnection, t)
		}
	}
	base, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrConnection, err)
	}
	switch base.Scheme {
	case "ws":
		base.Scheme = "http"
	case "wss":
		base.Scheme = "https"
	}
	base.Path = "/" + strings.Trim(s.opts.Path, "/") + "/"
	base.RawQuery = ""
	ctx, cancel := context.WithCancel(context.Background())
	sess := &eioSession{s: s, base: base, ctx: ctx, cancel: cancel, ready: make(chan error, 1)}
	var initial []string
	if transports[0] == "polling" {
		initial, err = sess.handshakePolling()
		if err == nil && contains(sess.open.Upgrades, "websocket") && contains(transports, "websocket") {
			sess.upgrade() // falls back to polling on failure
		}
	} else {
		initial, err = sess.handshakeWebsocket()
	}
	if err != nil {
		cancel()
		return fmt.Errorf("%w: %v", ErrConnection, err)
	}
	s.mu.Lock()
	s.session = sess
	s.mu.Unlock()
	sess.pong.Store(true)
	go sess.readLoop(initial)
	go sess.pingLoop()
	timer := time.NewTimer(s.opts.RequestTimeout)
	defer timer.Stop()
	select {
	case err = <-sess.ready:
	case <-timer.C:
		err = errors.New("timed out waiting for namespace connection")
	}
	if err != nil {
		sess.end()
		return fmt.Errorf("%w: %v", ErrConnection, err)
	}
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func (e *eioSession) query(transport string) string {
	q := url.Values{}
	q.Set("EIO", "3")
	q.Set("transport", transport)
	if e.open.SID != "" {
		q.Set("sid", e.open.SID)
	}
	if transport == "polling" {
		q.Set("b64", "1")
		q.Set("t", strconv.FormatInt(time.Now().UnixNano(), 36))
	}
	return q.Encode()
}

func (e *eioSession) pollURL() string {
	u := *e.base
	u.RawQuery = e.query("polling")
	return u.String()
}

func (e *eioSession) wsURL() string {
	u := *e.base
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else {
		u.Scheme = "ws"
	}
	u.RawQuery = e.query("websocket")
	return u.String()
}

func (e *eioSession) parseOpen(packet string) error {
	if !strings.HasPrefix(packet, "0") {
		return errors.New("OPEN packet not returned by server")
	}
	if err := json.Unmarshal([]byte(packet[1:]), &e.open); err != nil || e.open.SID == "" {
		return errors.New("invalid OPEN packet")
	}
	if e.open.PingInterval <= 0 {
		e.open.PingInterval = 25000
	}
	if e.open.PingTimeout <= 0 {
		e.open.PingTimeout = 5000
	}
	return nil
}

func (e *eioSession) handshakePolling() ([]string, error) {
	ctx, cancel := context.WithTimeout(e.ctx, e.s.opts.RequestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.pollURL(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := e.s.opts.HTTPClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("unexpected status code %d in server response", resp.StatusCode)
	}
	packets, err := DecodePayload(string(body))
	if err != nil || len(packets) == 0 {
		return nil, errors.New("unexpected response from server")
	}
	if err := e.parseOpen(packets[0]); err != nil {
		return nil, err
	}
	return packets[1:], nil
}

func (e *eioSession) dialWebsocket() (*websocket.Conn, error) {
	ctx, cancel := context.WithTimeout(e.ctx, e.s.opts.RequestTimeout)
	defer cancel()
	conn, _, err := websocket.Dial(ctx, e.wsURL(), &websocket.DialOptions{HTTPClient: e.s.opts.HTTPClient})
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(32 << 20)
	return conn, nil
}

func (e *eioSession) readWS(conn *websocket.Conn, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(e.ctx, timeout)
	defer cancel()
	_, data, err := conn.Read(ctx)
	return string(data), err
}

func (e *eioSession) handshakeWebsocket() ([]string, error) {
	conn, err := e.dialWebsocket()
	if err != nil {
		return nil, err
	}
	packet, err := e.readWS(conn, e.s.opts.RequestTimeout)
	if err == nil {
		err = e.parseOpen(packet)
	}
	if err != nil {
		conn.Close(websocket.StatusNormalClosure, "")
		return nil, err
	}
	e.ws = conn
	return nil, nil
}

// upgrade probes a WebSocket for the polling session and switches to it.
func (e *eioSession) upgrade() {
	conn, err := e.dialWebsocket()
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(e.ctx, e.s.opts.RequestTimeout)
	defer cancel()
	if conn.Write(ctx, websocket.MessageText, []byte("2probe")) != nil {
		conn.Close(websocket.StatusNormalClosure, "")
		return
	}
	reply, err := e.readWS(conn, e.s.opts.RequestTimeout)
	if err != nil || reply != "3probe" {
		conn.Close(websocket.StatusNormalClosure, "")
		return
	}
	if conn.Write(ctx, websocket.MessageText, []byte("5")) != nil {
		conn.Close(websocket.StatusNormalClosure, "")
		return
	}
	e.ws = conn
}

// send writes Engine.IO packets on the current transport.
func (e *eioSession) send(packets ...string) error {
	e.sendMu.Lock()
	defer e.sendMu.Unlock()
	if e.ended.Load() {
		return errors.New("connection closed")
	}
	ctx, cancel := context.WithTimeout(e.ctx, e.s.opts.RequestTimeout)
	defer cancel()
	if e.ws != nil {
		for _, p := range packets {
			if err := e.ws.Write(ctx, websocket.MessageText, []byte(p)); err != nil {
				return err
			}
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.pollURL(), strings.NewReader(EncodePayload(packets...)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "text/plain;charset=UTF-8")
	resp, err := e.s.opts.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status code %d in server response", resp.StatusCode)
	}
	return nil
}

func (e *eioSession) pingLoop() {
	interval := time.Duration(e.open.PingInterval) * time.Millisecond
	for !e.ended.Load() {
		if !e.pong.Load() {
			log.Info("PONG response has not been received, aborting")
			e.end()
			return
		}
		e.pong.Store(false)
		_ = e.send("2")
		select {
		case <-e.ctx.Done():
			return
		case <-time.After(interval):
		}
	}
}

func (e *eioSession) readLoop(initial []string) {
	for _, p := range initial {
		if !e.handle(p) {
			e.end()
			return
		}
	}
	pollTimeout := time.Duration(max(e.open.PingInterval, e.open.PingTimeout))*time.Millisecond + 5*time.Second
	for !e.ended.Load() {
		var packets []string
		if e.ws != nil {
			ctx, cancel := context.WithTimeout(e.ctx, pollTimeout)
			_, data, err := e.ws.Read(ctx)
			cancel()
			if err != nil {
				e.end()
				return
			}
			packets = []string{string(data)}
		} else {
			ctx, cancel := context.WithTimeout(e.ctx, pollTimeout)
			packets = e.poll(ctx)
			cancel()
			if packets == nil {
				e.end()
				return
			}
		}
		for _, p := range packets {
			if !e.handle(p) {
				e.end()
				return
			}
		}
	}
}

func (e *eioSession) poll(ctx context.Context) []string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, e.pollURL(), nil)
	if err != nil {
		return nil
	}
	resp, err := e.s.opts.HTTPClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil || resp.StatusCode != http.StatusOK {
		return nil
	}
	packets, err := DecodePayload(string(body))
	if err != nil {
		return nil
	}
	return packets
}

// handle processes one Engine.IO packet; false ends the session.
func (e *eioSession) handle(p string) bool {
	if p == "" {
		return true
	}
	switch p[0] {
	case '1': // close
		return false
	case '2': // ping (servers do not normally ping in v3)
		_ = e.send("3" + p[1:])
	case '3':
		e.pong.Store(true)
	case '4':
		return e.handleSocketIO(p[1:])
	case 'b': // base64 binary message: binary events are not supported
	}
	return true
}

func (e *eioSession) markReady(err error) {
	e.readyMu.Do(func() { e.ready <- err })
}

// handleSocketIO processes one Socket.IO packet in the default namespace.
func (e *eioSession) handleSocketIO(p string) bool {
	if p == "" {
		return true
	}
	kind, rest := p[0], p[1:]
	if strings.HasPrefix(rest, "/") {
		nsp, after, _ := strings.Cut(rest, ",")
		if nsp != "/" {
			return true
		}
		rest = after
	}
	switch kind {
	case '0':
		if e.sioConnected.CompareAndSwap(false, true) {
			e.s.mu.Lock()
			e.s.connected = true
			e.s.mu.Unlock()
			e.s.trigger("connect", nil)
			e.markReady(nil)
		}
	case '1':
		return false
	case '2':
		for len(rest) > 0 && rest[0] >= '0' && rest[0] <= '9' {
			rest = rest[1:] // ack id: Fair Play registers no callbacks
		}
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
			if json.Unmarshal(args[1], &data) != nil {
				return true
			}
		}
		e.s.trigger(name, data)
	case '4':
		if !e.sioConnected.Load() {
			e.markReady(fmt.Errorf("connection refused by the server: %s", rest))
			return false
		}
	}
	return true
}

// end tears the session down once and fires "disconnect" if the namespace
// was connected.
func (e *eioSession) end() {
	if !e.ended.CompareAndSwap(false, true) {
		return
	}
	e.markReady(errors.New("connection closed"))
	e.cancel()
	if e.ws != nil {
		e.ws.CloseNow()
	}
	s := e.s
	s.mu.Lock()
	if s.session == e {
		s.session = nil
	}
	was := s.connected && e.sioConnected.Load()
	if was {
		s.connected = false
	}
	s.mu.Unlock()
	if was {
		s.trigger("disconnect", nil)
	}
}

// Emit sends a Socket.IO event with zero or more JSON arguments.
func (s *SocketIO) Emit(event string, data ...any) error {
	s.mu.Lock()
	sess, connected := s.session, s.connected
	s.mu.Unlock()
	if sess == nil || !connected {
		return errors.New("not connected")
	}
	packet, err := EncodeEvent(event, data...)
	if err != nil {
		return err
	}
	return sess.send("4" + packet)
}

// Disconnect closes the connection (sending Socket.IO DISCONNECT and
// Engine.IO CLOSE) and fires "disconnect" if the namespace was connected.
// It is safe to call when already disconnected.
func (s *SocketIO) Disconnect() error {
	s.mu.Lock()
	sess := s.session
	s.mu.Unlock()
	if sess == nil {
		return nil
	}
	if s.Connected() {
		_ = sess.send("41", "1")
	} else {
		_ = sess.send("1")
	}
	sess.end()
	return nil
}

// EncodeEvent returns the Socket.IO EVENT packet body ("2[...]") for event.
func EncodeEvent(event string, data ...any) (string, error) {
	args := append([]any{event}, data...)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(args); err != nil {
		return "", err
	}
	return "2" + strings.TrimRight(b.String(), "\n"), nil
}

// utf16Len is a packet length as Engine.IO 3 (JavaScript) counts it.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// EncodePayload frames packets as an Engine.IO v3 text payload
// ("<length>:<packet>" with lengths in UTF-16 code units).
func EncodePayload(packets ...string) string {
	var b strings.Builder
	for _, p := range packets {
		b.WriteString(strconv.Itoa(utf16Len(p)))
		b.WriteByte(':')
		b.WriteString(p)
	}
	return b.String()
}

// DecodePayload splits an Engine.IO v3 text payload into packets.
func DecodePayload(payload string) ([]string, error) {
	var packets []string
	for len(payload) > 0 {
		colon := strings.IndexByte(payload, ':')
		if colon <= 0 {
			return nil, errors.New("invalid payload")
		}
		n, err := strconv.Atoi(payload[:colon])
		if err != nil || n < 0 {
			return nil, errors.New("invalid payload length")
		}
		payload = payload[colon+1:]
		i, units := 0, 0
		for units < n {
			if i >= len(payload) {
				return nil, errors.New("truncated payload")
			}
			r, size := utf8.DecodeRuneInString(payload[i:])
			if r >= 0x10000 {
				units += 2
			} else {
				units++
			}
			i += size
		}
		packets = append(packets, payload[:i])
		payload = payload[i:]
	}
	return packets, nil
}
