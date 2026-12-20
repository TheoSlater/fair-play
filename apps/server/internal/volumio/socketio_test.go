package volumio

import (
	"context"
	"reflect"
	"testing"
)

// Port of SocketProtocol.test_ordered_engineio_callback_does_not_spawn_a_thread_per_message:
// handlers run synchronously, in arrival order, on the reading goroutine.
func TestSocketProtocol_ordered_engineio_callback_does_not_spawn_a_thread_per_message(t *testing.T) {
	s := NewSocketIO(SocketOptions{})
	var received []any
	s.On("message", func(data any) { received = append(received, data) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess := &eioSession{s: s, ctx: ctx, cancel: cancel, ready: make(chan error, 1)}
	sess.handle(`42["message","one"]`)
	if !reflect.DeepEqual(received, []any{"one"}) {
		t.Fatalf("not delivered synchronously: %v", received)
	}
	sess.handle(`42["message","two"]`)
	if !reflect.DeepEqual(received, []any{"one", "two"}) {
		t.Fatalf("received = %v", received)
	}
}

func TestSocketProtocol_payload_framing_counts_utf16_units(t *testing.T) {
	packets := []string{`0{"sid":"x"}`, "40", `42["pushState",{"title":"Ingrid Sólveig’s 🎵"}]`, "6"}
	payload := EncodePayload(packets...)
	got, err := DecodePayload(payload)
	if err != nil || !reflect.DeepEqual(got, packets) {
		t.Fatalf("decode = %q, %v", got, err)
	}
	if EncodePayload("4🎵") != "3:4🎵" {
		t.Fatalf("astral length: %q", EncodePayload("4🎵"))
	}
	if _, err := DecodePayload("9:short"); err == nil {
		t.Fatal("truncated payload accepted")
	}
}

func TestSocketProtocol_namespace_connect_error_and_acks(t *testing.T) {
	s := NewSocketIO(SocketOptions{})
	var got []any
	s.On("pushState", func(data any) { got = append(got, data) })
	connects := 0
	s.On("connect", func(any) { connects++ })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess := &eioSession{s: s, ctx: ctx, cancel: cancel, ready: make(chan error, 1)}
	sess.handle("40")
	sess.handle("40")
	if connects != 1 || !s.Connected() || <-sess.ready != nil {
		t.Fatalf("connects=%d connected=%v", connects, s.Connected())
	}
	sess.handle(`4212["pushState",{"status":"play"}]`)   // with ack id
	sess.handle(`42/other,["pushState",{"status":"x"}]`) // other namespace ignored
	sess.handle(`42["noHandler"]`)
	if len(got) != 1 || got[0].(map[string]any)["status"] != "play" {
		t.Fatalf("got = %v", got)
	}
	refused := &eioSession{s: NewSocketIO(SocketOptions{}), ctx: ctx, cancel: cancel, ready: make(chan error, 1)}
	if refused.handle(`44"Unauthorized"`) || <-refused.ready == nil {
		t.Fatal("refusal not reported")
	}
}
