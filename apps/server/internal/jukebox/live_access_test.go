package jukebox

import (
	"bufio"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nexdynamic/fair-play/internal/access"
	"github.com/nexdynamic/fair-play/internal/live"
	"github.com/nexdynamic/fair-play/internal/settings"
)

// streamHarness is a harness with a real live broker behind /api/events.
func streamHarness(t *testing.T) *harness {
	t.Helper()
	h := newHarnessWith(t, func(s *Server) {
		broker := live.New()
		s.Stream = broker
		s.Events.BindLive(broker.Instance(), broker.Publish)
	})
	h.server.Events.Update(M{
		"queue": M{"queue": []any{}}, "connection": M{"connected": true},
		"votes": M{"votes": M{}, "people": M{}}, "libraryTracks": []any{}, "services": []any{},
		"settings": M{"revision": 1},
	})
	return h
}

// stream opens /api/events (with a ticket, when given) and returns the
// status and, for a 200, the fields of the first state event and a channel
// closed when the stream ends.
func (h *harness) stream(ticket string) (int, M, <-chan struct{}, context.CancelFunc) {
	h.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	path := "/api/events"
	if ticket != "" {
		path += "?ticket=" + ticket
	}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, h.http.URL+path, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		cancel()
		h.t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		cancel()
		return resp.StatusCode, nil, nil, func() {}
	}
	lines := bufio.NewScanner(resp.Body)
	var first M
	for first == nil && lines.Scan() {
		if data, ok := strings.CutPrefix(lines.Text(), "data: "); ok && data != "{}" {
			if err := json.Unmarshal([]byte(data), &first); err != nil {
				h.t.Fatal(err)
			}
		}
	}
	ended := make(chan struct{})
	go func() {
		for lines.Scan() {
		}
		resp.Body.Close()
		close(ended)
	}()
	h.t.Cleanup(cancel)
	return resp.StatusCode, first, ended, cancel
}

func (h *harness) ticket(token string) string {
	h.t.Helper()
	r := h.post("/api/events/ticket", token, M{})
	if r.Status != 200 || len(Str(r.Body, "ticket")) != 64 {
		h.t.Fatalf("ticket: %d %v", r.Status, r.Body)
	}
	return Str(r.Body, "ticket")
}

func waitEnded(t *testing.T, ended <-chan struct{}, want bool, why string) {
	t.Helper()
	select {
	case <-ended:
		if !want {
			t.Fatal(why)
		}
	case <-time.After(map[bool]time.Duration{true: 2 * time.Second, false: 100 * time.Millisecond}[want]):
		if want {
			t.Fatal(why)
		}
	}
}

func TestLiveStreamSendsOnlyWhatTheViewerMaySee(t *testing.T) {
	h := streamHarness(t)
	// Guests may see the queue, but not the library or likes.
	h.set(settings.RolesGuest, []any{string(access.QueueRead), string(access.QueueRequest)})
	token, _ := h.join("Gus")

	status, first, ended, stop := h.stream(h.ticket(token))
	if status != 200 {
		t.Fatalf("stream: %d", status)
	}
	for _, field := range []string{"queue", "connection", "settings"} {
		if _, ok := first[field]; !ok {
			t.Errorf("guest stream lacks %s: %v", field, first)
		}
	}
	for _, field := range []string{"votes", "libraryTracks", "services"} {
		if _, ok := first[field]; ok {
			t.Errorf("guest stream carries %s", field)
		}
	}
	// A change that doesn't touch what the guest sees keeps the stream.
	h.set(settings.InstanceName, "Elsewhere")
	waitEnded(t, ended, false, "stream ended on an unrelated change")
	// Gaining library.read changes the view: the stream ends so the browser
	// reconnects for a matching snapshot.
	h.set(settings.RolesGuest, []any{string(access.QueueRead), string(access.LibraryRead)})
	waitEnded(t, ended, true, "stream kept its old view after the role changed")
	stop()

	status, first, _, stop = h.stream(h.ticket(token))
	if status != 200 || first["votes"] == nil || first["libraryTracks"] == nil {
		t.Fatalf("after the change: %d %v", status, first)
	}
	stop()

	// Anonymous viewers see what not-joined people may read, and lose the
	// stream when public listening goes off.
	status, first, ended, stop = h.stream("")
	if status != 200 || first["queue"] == nil || first["votes"] == nil {
		t.Fatalf("anonymous: %d %v", status, first)
	}
	h.set(settings.AccessPublicRead, false)
	waitEnded(t, ended, true, "anonymous stream outlived public listening")
	stop()
	if status, _, _, _ := h.stream(""); status == http.StatusOK {
		t.Fatalf("anonymous with public listening off: %d", status)
	}
	// A signed-in person still streams, with a ticket.
	if status, _, _, stop := h.stream(h.ticket(token)); status != 200 {
		t.Fatalf("person with public listening off: %d", status)
	} else {
		stop()
	}
}

func TestLiveTicketsAreSingleUseAndFollowSessions(t *testing.T) {
	h := streamHarness(t)
	if r := h.post("/api/events/ticket", "", M{}); r.Status == 200 {
		t.Fatal("anonymous caller got a ticket")
	}
	token, profile := h.join("Gus")
	ticket := h.ticket(token)
	status, _, _, stop := h.stream(ticket)
	if status != 200 {
		t.Fatalf("stream: %d", status)
	}
	stop()
	// Used once, it's gone: the browser is told to get another.
	if status, _, _, _ := h.stream(ticket); status != http.StatusUnauthorized {
		t.Fatalf("reused ticket: %d", status)
	}
	if status, _, _, _ := h.stream(strings.Repeat("0", 64)); status != http.StatusUnauthorized {
		t.Fatalf("made-up ticket: %d", status)
	}
	// A ticket only works on the live stream.
	ticket = h.ticket(token)
	if r := h.get("/api/me/stats?ticket="+ticket, ""); r.Status == 200 {
		t.Fatal("ticket accepted outside the live stream")
	}
	// A ticket issued before the person's sessions were revoked is void.
	ticket = h.ticket(token)
	person := h.person(Str(profile, "id"))
	person.RefreshTokenKey()
	if err := h.app.Save(person); err != nil {
		t.Fatal(err)
	}
	if status, _, _, _ := h.stream(ticket); status != http.StatusUnauthorized {
		t.Fatalf("ticket outlived the session: %d", status)
	}
	// Expired tickets are refused.
	var tickets liveTickets
	issued, err := tickets.issue(person, time.Now().Add(-2*liveTicketTTL))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := tickets.redeem(issued, time.Now()); ok {
		t.Fatal("expired ticket redeemed")
	}
}

// TestLiveFieldsAreMapped finds every field the server publishes to the live
// state and checks it has a permission in liveFields.
func TestLiveFieldsAreMapped(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	found := map[string]string{}
	keysOf := func(lit *ast.CompositeLit, where string) {
		for _, elt := range lit.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if key, ok := kv.Key.(*ast.BasicLit); ok && key.Kind == token.STRING {
					name, _ := strconv.Unquote(key.Value)
					found[name] = where
				}
			}
		}
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		src, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		file, err := parser.ParseFile(fset, name, src, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			fn, ok := n.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				return true
			}
			// Variables passed to Events.Update in this function.
			passed := map[string]bool{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) != 1 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "Update" {
					return true
				}
				recv, ok := sel.X.(*ast.SelectorExpr)
				if !ok || recv.Sel.Name != "Events" {
					return true
				}
				switch arg := call.Args[0].(type) {
				case *ast.CompositeLit:
					keysOf(arg, fset.Position(arg.Pos()).String())
				case *ast.Ident:
					passed[arg.Name] = true
				}
				return true
			})
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				assign, ok := n.(*ast.AssignStmt)
				if !ok || len(assign.Lhs) != len(assign.Rhs) {
					return true
				}
				for i, lhs := range assign.Lhs {
					switch target := lhs.(type) {
					case *ast.Ident:
						if lit, ok := assign.Rhs[i].(*ast.CompositeLit); ok && passed[target.Name] {
							keysOf(lit, fset.Position(lit.Pos()).String())
						}
					case *ast.IndexExpr:
						if id, ok := target.X.(*ast.Ident); ok && passed[id.Name] {
							if key, ok := target.Index.(*ast.BasicLit); ok && key.Kind == token.STRING {
								name, _ := strconv.Unquote(key.Value)
								found[name] = fset.Position(key.Pos()).String()
							}
						}
					}
				}
				return true
			})
			return true
		})
	}
	if len(found) < 8 {
		t.Fatalf("found only %v: the scan is broken", found)
	}
	for field, where := range found {
		if _, ok := liveFields[field]; !ok {
			t.Errorf("%s publishes %q, which has no permission in liveFields", where, field)
		}
	}
}
