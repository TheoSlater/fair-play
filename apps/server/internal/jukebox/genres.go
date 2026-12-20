package jukebox

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"unicode"

	"github.com/nexdynamic/fair-play/internal/vibe"
	"github.com/pocketbase/dbx"
	"github.com/pocketbase/pocketbase/core"
)

// Genres: one shared vocabulary for tags on library tracks and collections.
// The seed (genres.json) covers the main genres and as many sub-genres as we
// know; anything a person types that isn't there becomes a custom genre, so it
// autocompletes for everyone afterwards. Last.fm tags only ever map onto
// existing genres, never create new ones.

//go:embed genres.json
var genreSeed []byte

type seedGenre struct {
	Name    string   `json:"name"`
	Parent  string   `json:"parent"`
	Aliases []string `json:"aliases"`
}

// Genre is one entry in the vocabulary as the browser sees it.
type Genre struct {
	Name   string `json:"name"`
	Parent string `json:"parent,omitempty"`
	Custom bool   `json:"custom,omitempty"`
	Uses   int    `json:"uses"`
}

const maxGenres = 12

func normGenre(text string) string { return vibe.NormaliseGenre(text) }

// cleanGenre is a typed genre made safe to display and store.
func cleanGenre(text string) string {
	name := Clean(strings.Join(strings.Fields(text), " "), 40)
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return ""
	}
	return name
}

type genreIndex struct {
	mu     sync.RWMutex
	byNorm map[string]string // normalised name or alias -> display name
}

func (g *genreIndex) lookup(text string) (string, bool) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	name, ok := g.byNorm[normGenre(text)]
	return name, ok
}

func (s *Server) loadGenres() error {
	var rows []struct {
		Name    string `db:"name"`
		Aliases string `db:"aliases"`
	}
	if err := s.db().NewQuery(`SELECT name, aliases FROM genres`).All(&rows); err != nil {
		return err
	}
	index := map[string]string{}
	for _, row := range rows {
		index[normGenre(row.Name)] = row.Name
	}
	for _, row := range rows {
		var aliases []string
		_ = json.Unmarshal([]byte(row.Aliases), &aliases)
		for _, alias := range aliases {
			if _, taken := index[normGenre(alias)]; !taken {
				index[normGenre(alias)] = row.Name
			}
		}
	}
	s.genres.mu.Lock()
	s.genres.byNorm = index
	s.genres.mu.Unlock()
	return nil
}

// seedGenres adds the built-in vocabulary, keeping custom genres and updating
// the seeded ones' parents and aliases. Idempotent.
func seedGenres(app core.App) error {
	var seed []seedGenre
	if err := json.Unmarshal(genreSeed, &seed); err != nil {
		return fmt.Errorf("genres.json: %w", err)
	}
	return app.RunInTransaction(func(tx core.App) error {
		for _, genre := range seed {
			aliases, _ := json.Marshal(genre.Aliases)
			if genre.Aliases == nil {
				aliases = []byte("[]")
			}
			_, err := tx.DB().NewQuery(`INSERT INTO genres (name, norm, parent, aliases, custom, createdBy)
				VALUES ({:name}, {:norm}, {:parent}, {:aliases}, 0, '')
				ON CONFLICT(norm) DO UPDATE SET name = excluded.name, parent = excluded.parent, aliases = excluded.aliases, custom = 0`).
				Bind(dbx.Params{"name": genre.Name, "norm": normGenre(genre.Name), "parent": genre.Parent, "aliases": string(aliases)}).Execute()
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// canonicalGenres turns what someone typed into vocabulary names, adding the
// ones we don't know yet as custom genres.
func (s *Server) canonicalGenres(raw []any, person string) ([]string, error) {
	out, seen, added := []string{}, map[string]bool{}, false
	for _, value := range raw {
		text, ok := value.(string)
		if !ok {
			return nil, userErr("Enter genres as text.")
		}
		name := cleanGenre(text)
		if name == "" || normGenre(name) == "" {
			continue
		}
		if known, ok := s.genres.lookup(name); ok {
			name = known
		} else {
			_, err := s.db().NewQuery(`INSERT INTO genres (name, norm, parent, aliases, custom, createdBy)
				VALUES ({:name}, {:norm}, '', '[]', 1, {:person}) ON CONFLICT(norm) DO NOTHING`).
				Bind(dbx.Params{"name": name, "norm": normGenre(name), "person": person}).Execute()
			if err != nil {
				return nil, err
			}
			added = true
		}
		if !seen[normGenre(name)] {
			seen[normGenre(name)] = true
			out = append(out, name)
		}
		if len(out) == maxGenres {
			break
		}
	}
	if added {
		if err := s.loadGenres(); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// mapTags maps crowd tags (Last.fm) onto known genres, most-used first.
func (s *Server) mapTags(tags []string, limit int) []string {
	out, seen := []string{}, map[string]bool{}
	for _, tag := range tags {
		if name, ok := s.genres.lookup(tag); ok && !seen[name] {
			seen[name] = true
			out = append(out, name)
			if len(out) == limit {
				break
			}
		}
	}
	return out
}

// genreList is the vocabulary for autocomplete, with how often each is used.
func (s *Server) genreList(e *core.RequestEvent) (any, error) {
	var rows []struct {
		Name   string `db:"name"`
		Parent string `db:"parent"`
		Custom bool   `db:"custom"`
	}
	if err := s.db().NewQuery(`SELECT name, parent, custom FROM genres ORDER BY name`).All(&rows); err != nil {
		return nil, err
	}
	uses := map[string]int{}
	for _, table := range []string{"library_tracks", "library_collections"} {
		var lists []string
		if err := s.db().NewQuery(`SELECT genres FROM ` + table + ` WHERE genres <> '[]'`).Column(&lists); err != nil {
			return nil, err
		}
		for _, raw := range lists {
			var names []string
			_ = json.Unmarshal([]byte(raw), &names)
			for _, name := range names {
				uses[name]++
			}
		}
	}
	genres := make([]Genre, 0, len(rows))
	for _, row := range rows {
		// Custom genres nobody uses any more drop out of suggestions.
		if row.Custom && uses[row.Name] == 0 {
			continue
		}
		genres = append(genres, Genre{Name: row.Name, Parent: row.Parent, Custom: row.Custom, Uses: uses[row.Name]})
	}
	sort.SliceStable(genres, func(i, j int) bool { return genres[i].Uses > genres[j].Uses })
	return M{"genres": genres}, nil
}
