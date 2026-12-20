// Package pycompat holds the small pieces of Python standard-library behaviour
// that the provider ports rely on to stay byte-for-byte faithful to the Python
// reference: urlsplit, quote/unquote, parse_qs, str.isspace/strip, truthiness,
// str(), float() and json.dumps(ensure_ascii=True, separators=(',', ':')).
//
// It is internal to internal/providers and deliberately minimal.
package pycompat

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SpaceClass is a regexp character class body matching what Python's re
// module treats as \s for str patterns (str.isspace characters).
const SpaceClass = `\t\n\v\f\r\x1c-\x1f \x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// S is Python's \s as a Go regexp class; NotS is Python's \S.
const (
	S    = `[` + SpaceClass + `]`
	NotS = `[^` + SpaceClass + `]`
)

// IsSpace reports whether r is whitespace according to Python's str.isspace.
func IsSpace(r rune) bool {
	switch {
	case r == '\t', r == '\n', r == '\v', r == '\f', r == '\r', r == ' ':
		return true
	case r >= 0x1c && r <= 0x1f:
		return true
	case r == 0x85, r == 0xa0, r == 0x1680, r == 0x2028, r == 0x2029, r == 0x202f, r == 0x205f, r == 0x3000:
		return true
	case r >= 0x2000 && r <= 0x200a:
		return true
	}
	return false
}

// Strip is Python's str.strip() with no arguments.
func Strip(s string) string { return strings.TrimFunc(s, IsSpace) }

// Len is Python's len() for a str: the number of code points.
func Len(s string) int { return utf8.RuneCountInString(s) }

// Trunc is Python's s[:n] for a str.
func Trunc(s string, n int) string {
	if n <= 0 {
		return ""
	}
	i := 0
	for pos := range s {
		if i == n {
			return s[:pos]
		}
		i++
	}
	return s
}

// Truthy is Python's bool(value) for JSON-shaped values.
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
	case float32:
		return x != 0
	case int:
		return x != 0
	case int64:
		return x != 0
	case json.Number:
		f, err := x.Float64()
		return err != nil || f != 0
	case map[string]any:
		return len(x) > 0
	case []any:
		return len(x) > 0
	case []map[string]any:
		return len(x) > 0
	case []string:
		return len(x) > 0
	}
	return true
}

// Or returns a if it is truthy, otherwise b (Python's `a or b`).
func Or(a, b any) any {
	if Truthy(a) {
		return a
	}
	return b
}

// Str is Python's str(value) for JSON-shaped values. Integral floats render
// as integers because JSON integers decode to float64 in Go.
func Str(v any) string {
	switch x := v.(type) {
	case nil:
		return "None"
	case string:
		return x
	case bool:
		if x {
			return "True"
		}
		return "False"
	case float64:
		if math.IsNaN(x) {
			return "nan"
		}
		if math.IsInf(x, 1) {
			return "inf"
		}
		if math.IsInf(x, -1) {
			return "-inf"
		}
		if x == math.Trunc(x) && math.Abs(x) < 1e16 {
			return strconv.FormatInt(int64(x), 10)
		}
		return strconv.FormatFloat(x, 'g', -1, 64)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case json.Number:
		return x.String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// ErrFloat is returned by Float when Python's float() would raise.
var ErrFloat = errors.New("could not convert to float")

// Float is Python's float(value) for JSON-shaped values.
func Float(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case json.Number:
		return parseFloatString(string(x))
	case string:
		return parseFloatString(x)
	}
	return 0, ErrFloat
}

func parseFloatString(s string) (float64, error) {
	s = Strip(s)
	if s == "" {
		return 0, ErrFloat
	}
	lower := strings.ToLower(strings.TrimLeft(s, "+-"))
	switch lower {
	case "nan", "inf", "infinity":
		neg := strings.HasPrefix(s, "-")
		if lower == "nan" {
			return math.NaN(), nil
		}
		if neg {
			return math.Inf(-1), nil
		}
		return math.Inf(1), nil
	}
	clean, ok := stripUnderscores(s)
	if !ok {
		return 0, ErrFloat
	}
	f, err := strconv.ParseFloat(clean, 64)
	if err != nil {
		var numErr *strconv.NumError
		if errors.As(err, &numErr) && errors.Is(numErr.Err, strconv.ErrRange) {
			return f, nil // Python yields inf/0 for out-of-range literals
		}
		return 0, ErrFloat
	}
	return f, nil
}

// stripUnderscores removes single underscores that sit between digits, as
// Python's numeric parsers allow, and rejects any other underscore.
func stripUnderscores(s string) (string, bool) {
	if !strings.Contains(s, "_") {
		return s, true
	}
	isDigit := func(b byte) bool { return b >= '0' && b <= '9' }
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '_' {
			if i == 0 || i == len(s)-1 || !isDigit(s[i-1]) || !isDigit(s[i+1]) {
				return "", false
			}
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String(), true
}

// Int is Python's int(value) for the JSON-shaped values the ports see.
func Int(v any) (int64, error) {
	switch x := v.(type) {
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case int:
		return int64(x), nil
	case int64:
		return x, nil
	case float64:
		if math.IsNaN(x) || math.IsInf(x, 0) || math.Abs(x) >= 9.2e18 {
			return 0, ErrFloat
		}
		return int64(math.Trunc(x)), nil
	case json.Number:
		return intString(string(x))
	case string:
		return intString(x)
	}
	return 0, ErrFloat
}

func intString(s string) (int64, error) {
	s, ok := stripUnderscores(Strip(s))
	if !ok || s == "" {
		return 0, ErrFloat
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return 0, ErrFloat
	}
	return n, nil
}

// ---------------------------------------------------------------- URLs

const unreserved = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_.-~"

// Quote is urllib.parse.quote(s, safe=safe) for a str (UTF-8 encoded).
func Quote(s, safe string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < 0x80 && (strings.IndexByte(unreserved, c) >= 0 || strings.IndexByte(safe, c) >= 0) {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

// QuotePlus is urllib.parse.quote_plus(s) with the default safe=”.
func QuotePlus(s string) string {
	return strings.ReplaceAll(Quote(s, " "), " ", "+")
}

// URLEncode is urllib.parse.urlencode for an ordered list of string pairs.
func URLEncode(pairs ...[2]string) string {
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, QuotePlus(p[0])+"="+QuotePlus(p[1]))
	}
	return strings.Join(parts, "&")
}

func unhex(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// Unquote is urllib.parse.unquote: %XX sequences become bytes, invalid ones
// stay as written, and the result is decoded as UTF-8 with replacement.
func Unquote(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			hi, ok1 := unhex(s[i+1])
			lo, ok2 := unhex(s[i+2])
			if ok1 && ok2 {
				b = append(b, hi<<4|lo)
				i += 2
				continue
			}
		}
		b = append(b, s[i])
	}
	return strings.ToValidUTF8(string(b), "�")
}

// UnquotePlus is urllib.parse.unquote_plus.
func UnquotePlus(s string) string { return Unquote(strings.ReplaceAll(s, "+", " ")) }

// ParseQS is urllib.parse.parse_qs(query) with keep_blank_values=False.
func ParseQS(query string) map[string][]string {
	out := map[string][]string{}
	if query == "" {
		return out
	}
	for _, field := range strings.Split(query, "&") {
		if field == "" {
			continue
		}
		name, value, found := strings.Cut(field, "=")
		if !found || value == "" {
			continue
		}
		key := UnquotePlus(name)
		out[key] = append(out[key], UnquotePlus(value))
	}
	return out
}

// URL is the result of urllib.parse.urlsplit.
type URL struct {
	Scheme, Netloc, Path, Query, Fragment string
}

const schemeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+-."

// SplitURL is urllib.parse.urlsplit (Python 3.11+ behaviour, including the
// bracketed-host checks). It returns an error where Python raises ValueError.
func SplitURL(raw string) (URL, error) {
	raw = strings.TrimLeftFunc(raw, func(r rune) bool { return r <= ' ' })
	for _, c := range []string{"\t", "\r", "\n"} {
		raw = strings.ReplaceAll(raw, c, "")
	}
	var u URL
	if i := strings.IndexByte(raw, ':'); i > 0 && raw[0] < 0x80 && isAlpha(raw[0]) {
		ok := true
		for j := 0; j < i; j++ {
			if strings.IndexByte(schemeChars, raw[j]) < 0 {
				ok = false
				break
			}
		}
		if ok {
			u.Scheme, raw = strings.ToLower(raw[:i]), raw[i+1:]
		}
	}
	if strings.HasPrefix(raw, "//") {
		delim := len(raw)
		for _, c := range "/?#" {
			if j := strings.IndexRune(raw[2:], c); j >= 0 && j+2 < delim {
				delim = j + 2
			}
		}
		u.Netloc, raw = raw[2:delim], raw[delim:]
		open, closeB := strings.Contains(u.Netloc, "["), strings.Contains(u.Netloc, "]")
		if open != closeB {
			return URL{}, errors.New("Invalid IPv6 URL")
		}
		if open && closeB {
			if err := checkBracketedNetloc(u.Netloc); err != nil {
				return URL{}, err
			}
		}
	}
	if before, after, found := strings.Cut(raw, "#"); found {
		raw, u.Fragment = before, after
	}
	if before, after, found := strings.Cut(raw, "?"); found {
		raw, u.Query = before, after
	}
	u.Path = raw
	return u, nil
}

func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func checkBracketedNetloc(netloc string) error {
	hostAndPort := netloc[strings.LastIndex(netloc, "@")+1:]
	before, bracketed, found := strings.Cut(hostAndPort, "[")
	if !found {
		return nil
	}
	if before != "" {
		return errors.New("Invalid IPv6 URL")
	}
	host, port, _ := strings.Cut(bracketed, "]")
	if port != "" && !strings.HasPrefix(port, ":") {
		return errors.New("Invalid IPv6 URL")
	}
	if strings.HasPrefix(host, "v") {
		return nil // IPvFuture; Python checks a looser pattern
	}
	addr, _, _ := strings.Cut(host, "%")
	ip := net.ParseIP(addr)
	if ip == nil || !strings.Contains(addr, ":") {
		return errors.New("An IPv4 address cannot be in brackets")
	}
	return nil
}

func (u URL) hostinfo() (host, port string, hasPort bool) {
	info := u.Netloc[strings.LastIndex(u.Netloc, "@")+1:]
	if _, bracketed, found := strings.Cut(info, "["); found {
		var rest string
		host, rest, _ = strings.Cut(bracketed, "]")
		_, port, _ = strings.Cut(rest, ":")
	} else {
		host, port, _ = strings.Cut(info, ":")
	}
	return host, port, port != ""
}

// Hostname is SplitResult.hostname: lower-cased, "" where Python gives None.
func (u URL) Hostname() string {
	host, _, _ := u.hostinfo()
	if host == "" {
		return ""
	}
	name, zone, found := strings.Cut(host, "%")
	if found {
		return strings.ToLower(name) + "%" + zone
	}
	return strings.ToLower(name)
}

// Port is SplitResult.port: ok=false where Python gives None, err where it raises.
func (u URL) Port() (port int, ok bool, err error) {
	_, raw, has := u.hostinfo()
	if !has {
		return 0, false, nil
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, false, errors.New("Port could not be cast to integer value")
		}
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 0 || n > 65535 {
		return 0, false, errors.New("Port out of range 0-65535")
	}
	return n, true, nil
}

// Userinfo is SplitResult.username/password: hasUser/hasPassword are false
// where Python gives None.
func (u URL) Userinfo() (user string, hasUser bool, password string, hasPassword bool) {
	i := strings.LastIndex(u.Netloc, "@")
	if i < 0 {
		return "", false, "", false
	}
	user, password, hasPassword = strings.Cut(u.Netloc[:i], ":")
	return user, true, password, hasPassword
}

// ---------------------------------------------------------------- JSON

// Pair is one key of an ordered JSON object.
type Pair struct {
	Key   string
	Value any
}

// Object is a JSON object whose keys keep insertion order, like a Python dict.
type Object []Pair

// Dumps is json.dumps(v, separators=(',', ':')) with Python's default
// ensure_ascii=True. Plain maps are written with sorted keys.
func Dumps(v any) string {
	var b strings.Builder
	dump(&b, v)
	return b.String()
}

func dump(b *strings.Builder, v any) {
	switch x := v.(type) {
	case nil:
		b.WriteString("null")
	case bool:
		if x {
			b.WriteString("true")
		} else {
			b.WriteString("false")
		}
	case string:
		dumpString(b, x)
	case int:
		b.WriteString(strconv.Itoa(x))
	case int64:
		b.WriteString(strconv.FormatInt(x, 10))
	case float64:
		b.WriteString(Str(x))
	case Object:
		b.WriteByte('{')
		for i, p := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			dumpString(b, p.Key)
			b.WriteByte(':')
			dump(b, p.Value)
		}
		b.WriteByte('}')
	case map[string]any:
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		obj := make(Object, 0, len(keys))
		for _, k := range keys {
			obj = append(obj, Pair{k, x[k]})
		}
		dump(b, obj)
	case []any:
		b.WriteByte('[')
		for i, item := range x {
			if i > 0 {
				b.WriteByte(',')
			}
			dump(b, item)
		}
		b.WriteByte(']')
	default:
		raw, _ := json.Marshal(x)
		b.Write(raw)
	}
}

func dumpString(b *strings.Builder, s string) {
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r >= ' ' && r <= '~':
				b.WriteRune(r)
			case r > 0xffff:
				r -= 0x10000
				fmt.Fprintf(b, `\u%04x\u%04x`, 0xd800|(r>>10)&0x3ff, 0xdc00|r&0x3ff)
			default:
				fmt.Fprintf(b, `\u%04x`, r)
			}
		}
	}
	b.WriteByte('"')
}

// Equal compares two JSON-shaped values the way Python's == does for decoded
// JSON (numbers compare by value whatever their Go type).
func Equal(a, b any) bool {
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	var va, vb any
	if json.Unmarshal(ja, &va) != nil || json.Unmarshal(jb, &vb) != nil {
		return false
	}
	return string(mustMarshal(va)) == string(mustMarshal(vb))
}

func mustMarshal(v any) []byte {
	b, _ := json.Marshal(v)
	return b
}

// Map returns v as a JSON object, or nil when it is not one.
func Map(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

// List returns v as a JSON array of any element type, or nil.
func List(v any) []any {
	switch x := v.(type) {
	case []any:
		return x
	case []map[string]any:
		out := make([]any, len(x))
		for i, m := range x {
			out[i] = m
		}
		return out
	}
	return nil
}

// Get is Python's d.get(key, default) on a value that should be a dict; a
// non-dict yields the default (Python would raise AttributeError).
func Get(v any, key string, def any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return def
	}
	if x, ok := m[key]; ok {
		return x
	}
	return def
}

// Copy is dict(m) — a shallow copy.
func Copy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m)+4)
	for k, v := range m {
		out[k] = v
	}
	return out
}

// O builds an ordered Object from alternating keys and values.
func O(kv ...any) Object {
	obj := make(Object, 0, len(kv)/2)
	for i := 0; i+1 < len(kv); i += 2 {
		obj = append(obj, Pair{Key: kv[i].(string), Value: kv[i+1]})
	}
	return obj
}
