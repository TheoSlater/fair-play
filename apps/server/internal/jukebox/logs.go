package jukebox

// The server's logs for administrators (docs/generalisation/hardening.md):
// PocketBase's request and application logs, read through Fair Play's own
// permission rather than a PocketBase superuser session in the browser.

import (
	"net/url"
	"strconv"
	"strings"

	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

const (
	logsPerPage  = 25
	logsMaxPage  = 400
	logsMaxQuery = 200
)

// logLevels are the levels the console filters by (slog's).
var logLevels = map[string]int{"debug": -4, "info": 0, "warn": 4, "error": 8}

// secretParams are query parameters whose values never leave the server,
// even in a log an administrator reads.
var secretParams = map[string]bool{"ticket": true, "token": true, "code": true, "state": true, "key": true, "password": true, "secret": true}

// adminLogs answers GET /api/admin/logs?page=&level=&q=.
func (s *Server) adminLogs(e *core.RequestEvent) (any, error) {
	query := e.Request.URL.Query()
	page := 1
	if raw := query.Get("page"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > logsMaxPage {
			return nil, userErr("Invalid page.")
		}
		page = n
	}
	where := dbx.And()
	if raw := query.Get("level"); raw != "" {
		level, ok := logLevels[raw]
		if !ok {
			return nil, userErr("Invalid level.")
		}
		where = dbx.And(where, dbx.HashExp{"level": level})
	}
	if term := strings.TrimSpace(query.Get("q")); term != "" {
		if len(term) > logsMaxQuery {
			return nil, userErr("Search is too long.")
		}
		where = dbx.And(where, dbx.Or(dbx.Like("message", term), dbx.Like("data", term), dbx.HashExp{"id": term}))
	}
	var total int
	if err := s.App.LogQuery().Select("count(*)").Where(where).Row(&total); err != nil {
		return nil, err
	}
	var logs []*core.Log
	if err := s.App.LogQuery().Where(where).OrderBy("created DESC", "id DESC").
		Limit(logsPerPage).Offset(int64((page - 1) * logsPerPage)).All(&logs); err != nil {
		return nil, err
	}
	items := make([]M, 0, len(logs))
	for _, log := range logs {
		items = append(items, M{"id": log.Id, "created": log.Created.String(), "level": log.Level, "message": log.Message, "data": redactLog(log.Data)})
	}
	return M{"items": items, "page": page, "totalPages": (total + logsPerPage - 1) / logsPerPage}, nil
}

// redactLog blanks secret query parameters in a log's URLs.
func redactLog(data map[string]any) map[string]any {
	out := make(map[string]any, len(data))
	for k, v := range data {
		if text, ok := v.(string); ok && (k == "url" || k == "referer") {
			v = redactURL(text)
		}
		out[k] = v
	}
	return out
}

func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.RawQuery == "" {
		return raw
	}
	values, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return u.Path
	}
	changed := false
	for key := range values {
		if secretParams[strings.ToLower(key)] {
			values[key] = []string{"redacted"}
			changed = true
		}
	}
	if changed {
		u.RawQuery = values.Encode()
	}
	return u.String()
}
