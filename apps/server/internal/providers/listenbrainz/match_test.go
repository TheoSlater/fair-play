package listenbrainz

import "testing"

func TestJudge(t *testing.T) {
	match := func(credit, name, release string) *Match {
		return &Match{RecordingMBID: "m", ArtistCredit: credit, RecordingName: name, ReleaseName: release}
	}
	for _, tc := range []struct {
		name  string
		query Query
		match *Match
		want  Verdict
	}{
		{"same release", Query{"Daft Punk", "One More Time", "Discovery"}, match("Daft Punk", "One More Time", "Discovery"), SameRelease},
		{"deluxe edition", Query{"Daft Punk", "One More Time", "Discovery (Deluxe Edition)"}, match("Daft Punk", "One More Time", "Discovery"), SameRelease},
		{"other release", Query{"Daft Punk", "One More Time", "Musique Vol. 1"}, match("Daft Punk", "One More Time", "Discovery"), Accepted},
		{"accents and punctuation", Query{"Beyoncé", "Déjà Vu", ""}, match("Beyonce", "Deja Vu", "B'Day"), Accepted},
		{"remaster note", Query{"The Beatles", "Let It Be - Remastered 2009", "Let It Be"}, match("The Beatles", "Let It Be", "Let It Be"), SameRelease},
		{"featured artist", Query{"Calvin Harris feat. Rihanna", "This Is What You Came For", ""}, match("Calvin Harris", "This Is What You Came For", "x"), Accepted},
		{"featured note in title", Query{"Calvin Harris", "Feel So Close (feat. Someone)", ""}, match("Calvin Harris", "Feel So Close", "x"), Accepted},
		{"same remix both ways", Query{"Lorde", "Royals (Kygo Remix)", ""}, match("Lorde", "Royals - Kygo Remix", "x"), Accepted},
		{"original mix", Query{"Artist", "Track (Original Mix)", ""}, match("Artist", "Track", "x"), Accepted},
		{"remix vs original", Query{"Lorde", "Royals (Kygo Remix)", ""}, match("Lorde", "Royals", "Pure Heroine"), Rejected},
		{"original vs remix", Query{"Lorde", "Royals", ""}, match("Lorde", "Royals (Kygo Remix)", "x"), Rejected},
		{"different remixer", Query{"Lorde", "Royals (Kygo Remix)", ""}, match("Lorde", "Royals (Jack Remix)", "x"), Rejected},
		{"radio edit", Query{"Daft Punk", "One More Time (Radio Edit)", ""}, match("Daft Punk", "One More Time", "x"), Rejected},
		{"live title", Query{"Oasis", "Wonderwall (Live)", ""}, match("Oasis", "Wonderwall", "x"), Rejected},
		{"live album", Query{"Oasis", "Wonderwall", "Familiar to Millions (Live)"}, match("Oasis", "Wonderwall", "(What's the Story) Morning Glory?"), Rejected},
		{"live release found", Query{"Oasis", "Wonderwall", "(What's the Story) Morning Glory?"}, match("Oasis", "Wonderwall", "Live at Knebworth"), Rejected},
		{"both live", Query{"Oasis", "Wonderwall - Live", "Familiar to Millions"}, match("Oasis", "Wonderwall (live)", "Familiar to Millions (Live)"), Accepted},
		{"acoustic", Query{"Artist", "Song - Acoustic", ""}, match("Artist", "Song", "x"), Rejected},
		{"collaboration credit", Query{"RY X", "Oceans", "Oceans"}, match("RY X & Ólafur Arnalds", "Oceans", "Oceans"), SameRelease},
		{"x collaboration", Query{"Fred again..", "Marea (we’ve lost dancing)", ""}, match("Fred again.. x The Blessed Madonna", "Marea (we’ve lost dancing)", "x"), Accepted},
		{"listed credit", Query{"Tom Misch, Yussef Dayes", "What Kinda Music", ""}, match("Tom Misch & Yussef Dayes", "What Kinda Music", "x"), Accepted},
		{"leading article", Query{"Shamen", "Hyperreal", ""}, match("The Shamen", "Hyperreal", "En-Tact"), Accepted},
		{"article and listed guest", Query{"The Notorious B.I.G.", "Sky's the Limit (feat. 112) [2014 Remaster]", ""}, match("Notorious B.I.G., 112", "Sky's The Limit", "x"), Accepted},
		{"name prefix only", Query{"RY", "Oceans", ""}, match("RY X", "Oceans", "x"), Rejected},
		{"other artist", Query{"Daft Punk", "One More Time", ""}, match("Daft Funk", "One More Time", "x"), Rejected},
		{"other title", Query{"Daft Punk", "One More Time", ""}, match("Daft Punk", "One Last Time", "x"), Rejected},
		{"no match", Query{"Daft Punk", "One More Time", ""}, nil, Rejected},
	} {
		if got := Judge(tc.query, tc.match); got != tc.want {
			t.Errorf("%s: Judge = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestText(t *testing.T) {
	for in, want := range map[string]string{
		"Chase & Status": "chase and status", "Beyoncé": "beyonce", "Don’t Stop": "dont stop", "  A/B  ": "a b",
	} {
		if got := Text(in); got != want {
			t.Errorf("Text(%q) = %q, want %q", in, got, want)
		}
	}
}
