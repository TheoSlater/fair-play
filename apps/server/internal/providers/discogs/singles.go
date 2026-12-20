package discogs

import (
	"context"
	"net/url"
	"strings"
)

// Single is a title independently classified by Discogs. Search results
// include releases where the requested style belongs to just one remix,
// so require it to be the primary style and prefer single-style records.
type Single struct{ Artist, Title string }

func (c *Client) Singles(ctx context.Context, genre, window string) ([]Single, error) {
	q := url.Values{"type": {"master"}, "format": {"Single"}, "per_page": {"100"}, "sort": {"have"}, "sort_order": {"desc"}}
	field := "style"
	switch strings.ToLower(genre) {
	case "jazz", "rock", "electronic", "classical", "reggae", "blues", "hip hop", "pop", "latin", "funk / soul", "folk, world, & country":
		field = "genre"
	}
	q.Set(field, genre)
	lo, hi, span := strings.Cut(window, "-")
	if window != "" && !span {
		q.Set("year", window)
	}
	var doc struct {
		Results []struct {
			Title                string
			Year                 string
			Style, Genre, Format []string
		}
	}
	if err := c.get(ctx, "/database/search", q, &doc, nil); err != nil {
		return nil, err
	}
	var exact, other []Single
	for _, r := range doc.Results {
		tags := r.Style
		if field == "genre" {
			tags = r.Genre
		}
		if len(tags) == 0 || matchText(tags[0]) != matchText(genre) || unsuitable(r.Format) {
			continue
		}
		if span && (r.Year < lo || r.Year > hi) {
			continue
		}
		artist, title, ok := strings.Cut(r.Title, " - ")
		artist = artistSuffix.ReplaceAllString(strings.TrimSuffix(artist, "*"), "")
		if !ok || artist == "" || title == "" || strings.Contains(title, " / ") || strings.ContainsAny(artist+title, "\"\\") || strings.EqualFold(artist, "Various") {
			continue
		}
		single := Single{Artist: artist, Title: title}
		if len(tags) == 1 {
			exact = append(exact, single)
		} else {
			other = append(other, single)
		}
	}
	return append(exact, other...), nil
}
