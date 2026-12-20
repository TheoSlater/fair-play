package listenbrainz

import (
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// Verdict says whether a lookup answer is the track that was asked about.
type Verdict int

const (
	Rejected Verdict = iota
	// Accepted is the same recording, with its release unconfirmed.
	Accepted
	// SameRelease is the same recording on the album that was asked about.
	SameRelease
)

// versionWords mark a recording that differs from the original: a different
// mix, a live performance or another take. Remasters and featured-artist notes
// are the same recording and do not count.
var versionWords = map[string]bool{
	"remix": true, "remixed": true, "rmx": true, "mix": true, "mixed": true, "edit": true, "live": true,
	"acoustic": true, "unplugged": true, "instrumental": true, "demo": true, "dub": true, "rework": true,
	"reworked": true, "vip": true, "extended": true, "version": true, "session": true, "sessions": true,
	"karaoke": true, "cover": true, "reprise": true, "bootleg": true, "flip": true, "orchestral": true,
	"stripped": true, "acapella": true, "rerecorded": true,
}

// originalNotes describe the original recording despite version words.
var originalNotes = map[string]bool{"original mix": true, "original version": true, "album version": true, "original": true}

var year = regexp.MustCompile(`\b(19|20)\d\d\b`)

// sameRecordingNotes are bracketed notes that leave the recording unchanged.
var sameRecordingNotes = regexp.MustCompile(`(?i)\b(remaster(ed)?|deluxe|expanded|anniversary|edition|bonus|explicit|clean|mono|stereo|single|album|original|feat|ft|featuring|with|from)\b`)

var (
	bracketed = regexp.MustCompile(`\s*(\([^()]*\)|\[[^\[\]]*\])`)
	dashNote  = regexp.MustCompile(`\s+[-–—]\s+(.*)$`)
)

var fold = transform.Chain(norm.NFKD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)

// Text folds case, accents and punctuation the way ListenBrainz's own lookup does.
func Text(value string) string {
	folded, _, err := transform.String(fold, value)
	if err != nil {
		folded = value
	}
	folded = strings.ToLower(strings.NewReplacer("&", " and ", "+", " and ", "’", "", "'", "").Replace(folded))
	var out strings.Builder
	space := false
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			if space && out.Len() > 0 {
				out.WriteByte(' ')
			}
			out.WriteRune(r)
			space = false
		} else {
			space = true
		}
	}
	return out.String()
}

// splitTitle separates a title from its bracketed and dashed notes.
func splitTitle(title string) (base string, notes []string) {
	for {
		if match := dashNote.FindStringSubmatchIndex(title); match != nil && match[0] > 0 {
			notes = append(notes, title[match[2]:match[3]])
			title = title[:match[0]]
			continue
		}
		loc := bracketed.FindAllStringIndex(title, -1)
		if len(loc) == 0 {
			break
		}
		last := loc[len(loc)-1]
		if last[1] != len(title) && strings.TrimSpace(title[last[1]:]) != "" {
			break
		}
		if last[0] == 0 {
			break
		}
		notes = append(notes, strings.Trim(strings.TrimSpace(title[last[0]:last[1]]), "()[]"))
		title = title[:last[0]]
	}
	return Text(title), notes
}

// version is the notes that describe a different recording, folded and sorted
// by appearance, so "Song (Radio Edit)" and "Song - Radio Edit" agree.
func version(notes []string) string {
	parts := []string{}
	for i := len(notes) - 1; i >= 0; i-- {
		note := Text(year.ReplaceAllString(notes[i], ""))
		if note == "" || originalNotes[note] {
			continue
		}
		different := false
		for _, word := range strings.Fields(note) {
			if versionWords[word] {
				different = true
			}
		}
		if !different && sameRecordingNotes.MatchString(note) {
			continue
		}
		if different {
			parts = append(parts, sameRecordingNotes.ReplaceAllString(note, ""))
		} else {
			// Unknown notes are kept: they may name a remixer or performance.
			parts = append(parts, note)
		}
	}
	return Text(strings.Join(parts, " "))
}

func isLive(text string) bool {
	for _, word := range strings.Fields(Text(text)) {
		if word == "live" || word == "unplugged" {
			return true
		}
	}
	return false
}

// leadArtist is the first credited artist ("A & B", "A feat. B" -> "A").
// "x" is left alone here because it is part of names like "RY X".
func leadArtist(artist string) string {
	lower := strings.ToLower(artist)
	cut := len(artist)
	for _, sep := range []string{" feat. ", " feat ", " ft. ", " featuring ", ", ", " & ", " and ", " / ", " with ", " vs. ", " vs "} {
		if i := strings.Index(lower, sep); i > 0 && i < cut {
			cut = i
		}
	}
	return Text(artist[:cut])
}

var joinWords = []string{"and", "feat", "featuring", "ft", "x", "with", "vs"}

// joined reports whether credit is artist followed by more credited artists.
func joined(credit, artist string) bool {
	for _, join := range joinWords {
		if strings.HasPrefix(credit, artist+" "+join+" ") {
			return true
		}
	}
	return false
}

func sameArtist(asked, credit string) bool {
	a, c := strings.TrimPrefix(Text(asked), "the "), strings.TrimPrefix(Text(credit), "the ")
	if a == "" || c == "" {
		return false
	}
	if a == c || joined(c, a) || joined(a, c) {
		return true
	}
	lead := strings.TrimPrefix(leadArtist(asked), "the ")
	return lead != "" && lead == strings.TrimPrefix(leadArtist(credit), "the ")
}

// SameAlbum compares album titles without edition notes.
func SameAlbum(asked, found string) bool {
	if strings.TrimSpace(asked) == "" || strings.TrimSpace(found) == "" {
		return false
	}
	askedBase, askedNotes := splitTitle(asked)
	foundBase, foundNotes := splitTitle(found)
	return askedBase == foundBase && isLive(strings.Join(askedNotes, " ")) == isLive(strings.Join(foundNotes, " "))
}

// Judge checks a lookup answer carefully. The artist must agree, the title must
// agree once notes are set aside, and any note that marks a different version
// (remix, edit, live, acoustic…) must appear on both sides. A live album on
// one side only is a different performance.
func Judge(query Query, match *Match) Verdict {
	if match == nil || match.RecordingMBID == "" || !sameArtist(query.Artist, match.ArtistCredit) {
		return Rejected
	}
	askedBase, askedNotes := splitTitle(query.Title)
	foundBase, foundNotes := splitTitle(match.RecordingName)
	if askedBase == "" || askedBase != foundBase || version(askedNotes) != version(foundNotes) {
		return Rejected
	}
	askedLive := isLive(query.Title) || isLive(query.Album)
	foundLive := isLive(match.RecordingName) || isLive(match.ReleaseName)
	if askedLive != foundLive {
		return Rejected
	}
	if SameAlbum(query.Album, match.ReleaseName) {
		return SameRelease
	}
	return Accepted
}
