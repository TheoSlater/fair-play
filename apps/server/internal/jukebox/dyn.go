package jukebox

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// M is an open JSON object. Tracks, Volumio states and the playback engine's
// state are open-ended documents (persisted and sent to the browser as JSON),
// so they stay maps; these helpers read them with Python's forgiving semantics.
type M = map[string]any

// Str reads a string field ("" when missing or not a string).
func Str(m M, key string) string {
	if m == nil {
		return ""
	}
	s, _ := m[key].(string)
	return s
}

// AnyStr is Python's str(value or ”): numbers and booleans become text.
func AnyStr(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return ""
	case float64:
		if x == 0 {
			return ""
		}
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'f', -1, 64)
	case int:
		if x == 0 {
			return ""
		}
		return strconv.Itoa(x)
	case int64:
		if x == 0 {
			return ""
		}
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

// Num reads a number field; strings holding numbers count (Python float(x or 0)).
func Num(m M, key string) float64 {
	if m == nil {
		return 0
	}
	return ToFloat(m[key])
}

// NumOr reads a number field, or def when it is missing or null.
func NumOr(m M, key string, def float64) float64 {
	if m == nil {
		return def
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	return ToFloat(v)
}

// ToFloat is float(value or 0) without raising: anything unreadable is 0.
func ToFloat(v any) float64 {
	switch x := v.(type) {
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) {
			return 0
		}
		return x
	case float32:
		return float64(x)
	case int:
		return float64(x)
	case int64:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0
		}
		return f
	}
	return 0
}

// Bool is Python truthiness for a field.
func Bool(m M, key string) bool {
	if m == nil {
		return false
	}
	return Truthy(m[key])
}

// Truthy is Python truthiness.
func Truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case json.Number:
		f, _ := x.Float64()
		return f != 0
	case []any:
		return len(x) > 0
	case M:
		return len(x) > 0
	}
	return true
}

// Has reports a key that is present and not null.
func Has(m M, key string) bool {
	if m == nil {
		return false
	}
	v, ok := m[key]
	return ok && v != nil
}

// Obj reads a nested object (nil when missing or not an object).
func Obj(m M, key string) M {
	if m == nil {
		return nil
	}
	o, _ := m[key].(M)
	return o
}

// List reads an array field.
func List(m M, key string) []any {
	if m == nil {
		return nil
	}
	l, _ := m[key].([]any)
	return l
}

// With is dict(m, **changes): a shallow copy with keys replaced. A nil value
// stores JSON null (Python None), it does not delete the key.
func With(m M, kv ...any) M {
	out := make(M, len(m)+len(kv)/2)
	for k, v := range m {
		out[k] = v
	}
	for i := 0; i+1 < len(kv); i += 2 {
		out[kv[i].(string)] = kv[i+1]
	}
	return out
}

// Merge is dict(m, **changes) with a map of changes.
func Merge(m M, changes M) M {
	out := make(M, len(m)+len(changes))
	for k, v := range m {
		out[k] = v
	}
	for k, v := range changes {
		out[k] = v
	}
	return out
}

// Clone deep-copies a JSON document.
func Clone(m M) M {
	if m == nil {
		return nil
	}
	b, _ := json.Marshal(m)
	var out M
	_ = json.Unmarshal(b, &out)
	return out
}

// Normalise round-trips a value through JSON so numbers are float64 and
// nested maps are M, as they would be after loading from storage.
func Normalise(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}
