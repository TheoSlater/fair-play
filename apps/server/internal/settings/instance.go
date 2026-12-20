package settings

import (
	"strings"
	"time"
	_ "time/tzdata" // zones load whatever the host has installed
	"unicode"

	"golang.org/x/text/language"
)

// Keys of Fair Play's own settings. The web client mirrors the public ones in
// apps/web/src/lib/api/settings.ts.
const (
	InstanceName        = "instance.name"
	InstanceDescription = "instance.description"
	InstanceTimezone    = "instance.timezone"
	InstanceLocale      = "instance.locale"
	TermsRoom           = "terms.room"
	AccessGuests        = "access.guests"
	AccessPublicRead    = "access.publicRead"
	FeatureVibes        = "features.vibes"
	FeatureRecord       = "features.record"
)

// Instance is the registry of Fair Play's application settings.
func Instance() *Registry {
	defs := append(instanceDefinitions(), playbackDefinitions()...)
	defs = append(defs, identityDefinitions()...)
	defs = append(defs, dataDefinitions()...)
	return NewRegistry(defs...)
}

func instanceDefinitions() []Definition {
	return []Definition{
		Definition{Key: InstanceName, Kind: KindString, Scope: Public, Label: "Name",
			Description: "Shown in the browser tab and on the home screen.", Default: "Fair Play", Max: 60, Check: nonEmpty("Name")},
		Definition{Key: InstanceDescription, Kind: KindText, Scope: Public, Label: "Description", Default: "", Max: 280},
		Definition{Key: TermsRoom, Kind: KindString, Scope: Public, Label: "Room",
			Description: "What people call the place the music plays, as in “Office Likes”.", Default: "room", Max: 24, Check: roomWord},
		Definition{Key: InstanceTimezone, Kind: KindString, Scope: Public, Label: "Time zone",
			Description: "Days, schedules and stats follow this clock. Empty uses the server's.", Default: "", Max: 64,
			Restart: true, Check: timezone},
		Definition{Key: InstanceLocale, Kind: KindString, Scope: Public, Label: "Language and region",
			Description: "How dates and times are written.", Default: "en", Max: 35, Check: locale},
		Definition{Key: AccessGuests, Kind: KindBool, Scope: Public, Label: "Guests",
			Description: "Anyone can join with just a name.", Default: true},
		Definition{Key: AccessPublicRead, Kind: KindBool, Scope: Public, Label: "Public listening",
			Description: "People who haven't joined can see what's playing and the library.", Default: true},
		Definition{Key: FeatureVibes, Kind: KindBool, Scope: Public, Label: "Vibes", Default: true},
		Definition{Key: FeatureRecord, Kind: KindBool, Scope: Public, Label: "Track Record", Default: true},
	}
}

func nonEmpty(label string) func(any) (any, error) {
	return func(v any) (any, error) {
		if v.(string) == "" {
			return nil, &Invalid{Msg: label + " can't be empty."}
		}
		return v, nil
	}
}

// roomWord is a lowercase noun of letters, spaces, hyphens and apostrophes.
func roomWord(v any) (any, error) {
	word := strings.ToLower(v.(string))
	if word == "" {
		return nil, &Invalid{Key: TermsRoom, Msg: "Room can't be empty."}
	}
	for _, r := range word {
		if !unicode.IsLetter(r) && r != ' ' && r != '-' && r != '\'' && r != '’' {
			return nil, &Invalid{Key: TermsRoom, Msg: "Room may use letters, spaces and hyphens."}
		}
	}
	return word, nil
}

// timezone is an IANA zone name Go can load, or "" for the server's own.
func timezone(v any) (any, error) {
	name := v.(string)
	if name == "" {
		return "", nil
	}
	if strings.EqualFold(name, "local") {
		return nil, &Invalid{Key: InstanceTimezone, Msg: "Choose a time zone such as Europe/London."}
	}
	if _, err := time.LoadLocation(name); err != nil {
		return nil, &Invalid{Key: InstanceTimezone, Msg: "Choose a time zone such as Europe/London."}
	}
	return name, nil
}

// locale is a well-formed BCP 47 tag, canonicalised.
func locale(v any) (any, error) {
	tag, err := language.Parse(v.(string))
	if err != nil || tag == language.Und {
		return nil, &Invalid{Key: InstanceLocale, Msg: "Choose a language tag such as en-GB."}
	}
	return tag.String(), nil
}

// Zone is the configured time zone, or time.Local when none is set.
func (s *Store) Zone() *time.Location {
	if name := s.String(InstanceTimezone); name != "" {
		if zone, err := time.LoadLocation(name); err == nil {
			return zone
		}
	}
	return time.Local
}
