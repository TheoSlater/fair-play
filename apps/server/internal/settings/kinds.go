package settings

import (
	"fmt"
	"strings"
)

// maxListItems bounds a list setting.
const maxListItems = 200

// validateMore converts list settings (whole numbers are validated with the
// other kinds in Validate):
//
//   - KindList takes a JSON array of strings, or in the environment a
//     comma-separated list. Items are trimmed, empty ones dropped, duplicates
//     removed; Max bounds each item. A nil default means "built in": the
//     reader decides what that is.
func (d Definition) validateMore(raw any, fromEnv bool) (any, error) {
	bad := func(format string, args ...any) error {
		return &Invalid{Key: d.Key, Msg: fmt.Sprintf(format, args...)}
	}
	switch d.Kind {
	case KindList:
		var items []string
		switch v := raw.(type) {
		case []string:
			items = v
		case []any:
			for _, item := range v {
				text, ok := item.(string)
				if !ok {
					return nil, bad("%s must be a list of text.", d.Label)
				}
				items = append(items, text)
			}
		case string:
			if !fromEnv {
				return nil, bad("%s must be a list of text.", d.Label)
			}
			items = strings.Split(v, ",")
		default:
			return nil, bad("%s must be a list of text.", d.Label)
		}
		out, seen := []string{}, map[string]bool{}
		for _, item := range items {
			item = strings.TrimSpace(item)
			if item == "" || seen[item] {
				continue
			}
			if strings.ContainsAny(item, "\r\n") {
				return nil, bad("%s items must be one line.", d.Label)
			}
			if d.Max > 0 && len([]rune(item)) > d.Max {
				return nil, bad("%s items must be at most %d characters.", d.Label, d.Max)
			}
			seen[item] = true
			out = append(out, item)
		}
		if len(out) > maxListItems {
			return nil, bad("%s can have at most %d items.", d.Label, maxListItems)
		}
		return out, nil
	}
	return nil, fmt.Errorf("setting %s: unsupported kind %q", d.Key, d.Kind)
}

// Int is Running for a whole-number setting.
func (s *Store) Int(key string) int {
	n, _ := s.Running(key).(int)
	return n
}

// List is Running for a list setting; nil means the setting has no value
// (a nil default: built in).
func (s *Store) List(key string) []string {
	list, _ := s.Running(key).([]string)
	return list
}

// Stored reports whether a setting has a value of its own (stored or from
// the environment) rather than its default.
func (s *Store) Stored(key string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, source := s.current(key)
	return source != FromDefault
}

// Locked reports a setting the environment enforces.
func (s *Store) Locked(key string) bool {
	_, locked := s.env[key]
	return locked
}

// Check validates a value for a key without storing it: what Set would
// store, or the error it would return.
func (s *Store) Check(key string, raw any) (any, error) {
	d, ok := s.registry.defs[key]
	if !ok {
		return nil, ErrUnknown
	}
	if _, locked := s.env[key]; locked {
		return nil, ErrLocked
	}
	return d.Validate(raw, false)
}

// Default is a setting's default value.
func (s *Store) Default(key string) any {
	return s.registry.defs[key].Default
}

// Registry is the store's registry.
func (s *Store) Registry() *Registry { return s.registry }
