package volumio

import (
	"context"
	"fmt"
	"time"

	"github.com/nexdynamic/fair-play/internal/devtrace"
)

// What the developer tools show of Volumio's socket: each event sent, each
// push received and, for state pushes, what changed.

// stateKeys are the state fields a change is reported for; seek moves on its
// own and is left out.
var stateKeys = []string{"status", "title", "artist", "album", "service", "uri", "volume", "mute", "random", "repeat", "duration"}

func traceSent(from, event string, data any) {
	label := "socket emit " + event
	switch v := data.(type) {
	case nil:
	case int, int64, float64:
		label += fmt.Sprintf(" %v", v)
	case map[string]any:
		if item, ok := v["item"].(map[string]any); ok {
			if title, _ := item["title"].(string); title != "" {
				label += " “" + title + "”"
			}
		}
	}
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindVolumio, From: from, To: "volumio", Label: label, Detail: map[string]any{"event": event}})
}

func traceReceived(event, label string, detail map[string]any, trace string) {
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindVolumio, From: "volumio", To: "engine", Label: label, Detail: detail, Trace: trace})
}

// traceState reports a state push and how it differs from the last one.
func traceState(before, after map[string]any, rtt float64, timed bool, trace string) {
	changes := map[string]any{}
	names := ""
	for _, k := range stateKeys {
		if before != nil && pyEq(before[k], after[k]) {
			continue
		}
		if before == nil && after[k] == nil {
			continue
		}
		changes[k] = []any{before[k], after[k]}
		if names != "" {
			names += ", "
		}
		names += k
	}
	label := "pushState"
	if names != "" {
		label += " " + names
	}
	e := devtrace.Event{Kind: devtrace.KindVolumio, From: "volumio", To: "engine", Label: label, Trace: trace, Detail: map[string]any{"changes": changes, "seek": after["seek"]}}
	if timed {
		d := time.Duration(rtt * float64(time.Second))
		e.Ms = devtrace.Ms(d)
		devtrace.Default.Call("volumio", d, false)
	}
	devtrace.Default.Emit(e)
}

// traceSearch reports one plugin search on its own socket.
func traceSearch(ctx context.Context, plugin, term string, start time.Time, items int, err error) {
	origin := devtrace.From(ctx)
	from := origin.From
	if from == "" {
		from = "search"
	}
	elapsed := time.Since(start)
	failed := err != nil && ctx.Err() == nil
	devtrace.Default.Call("plugin:"+plugin, elapsed, failed)
	kind, label := devtrace.KindSearch, fmt.Sprintf("pushBrowseLibrary %s, %d items", plugin, items)
	switch {
	case ctx.Err() != nil:
		label = "search " + plugin + " stopped"
	case err != nil:
		kind, label = devtrace.KindError, "search "+plugin+" did not answer"
	}
	devtrace.Default.Emit(devtrace.Event{Kind: kind, From: "volumio", To: from, Label: label, Trace: origin.Trace, Person: origin.Person, Ms: devtrace.Ms(elapsed),
		Detail: map[string]any{"plugin": plugin, "term": term, "items": items}})
}

func traceSearchSent(ctx context.Context, plugin, term string) {
	origin := devtrace.From(ctx)
	from := origin.From
	if from == "" {
		from = "search"
	}
	devtrace.Default.Emit(devtrace.Event{Kind: devtrace.KindSearch, From: from, To: "volumio", Label: fmt.Sprintf("socket emit search %s “%s”", plugin, term),
		Trace: origin.Trace, Person: origin.Person, Detail: map[string]any{"plugin": plugin, "term": term}})
}

func countItems(result map[string]any) int {
	n := 0
	nav, _ := result["navigation"].(map[string]any)
	lists, _ := nav["lists"].([]any)
	for _, l := range lists {
		if list, ok := l.(map[string]any); ok {
			items, _ := list["items"].([]any)
			n += len(items)
		}
	}
	return n
}
