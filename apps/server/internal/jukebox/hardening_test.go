package jukebox

import (
	"errors"
	"net/http"
	"testing"

	"github.com/nexdynamic/fair-play/internal/access"
)

func TestAlbumArtPassesOnlyVolumioParameters(t *testing.T) {
	h := newHarness(t)
	if got := h.server.ArtSource("/albumart?web=Artist/Album/large&path=%2Fmnt&cacheid=3"); got == "" {
		t.Fatal("Volumio's own artwork URL refused")
	}
	for _, source := range []string{"/albumart?sourceicon=x", "/albumart?web=a&cmd=reboot", "/albumart?"} {
		if got := h.server.ArtSource(source); got != "" {
			t.Errorf("%s passed as %s", source, got)
		}
	}
}

func TestArtFetchesAreRateLimitedPerAddress(t *testing.T) {
	h := newHarness(t)
	for range limitArt.max {
		if !h.server.ident.limits.allow(limitArt, "ip:192.0.2.1") {
			t.Fatal("limited too early")
		}
	}
	// Cache misses past the limit are refused before any fetch.
	if r := h.get("/api/art?src=/albumart%3Fweb%3Da", ""); r.Status == http.StatusTooManyRequests {
		t.Fatal("another address was limited")
	}
	if h.server.ident.limits.allow(limitArt, "ip:192.0.2.1") {
		t.Fatal("over the limit")
	}
}

func TestBatchesAreBoundedWithoutABatchSetting(t *testing.T) {
	h := newHarness(t)
	token, _ := h.join("Gus")
	tracks := make([]any, maxBatch+1)
	for i := range tracks {
		tracks[i] = track
	}
	if r := h.post("/api/requests", token, M{"tracks": tracks}); r.Status != http.StatusBadRequest || Str(r.Body, "code") != "batch_limit" {
		t.Fatalf("oversized batch: %d %v", r.Status, r.Body)
	}
}

func TestPublicMessagesNeverCarryInternalErrors(t *testing.T) {
	if got := publicMessage(errors.New("open /srv/pb_data/data.db: disk I/O error"), "fallback"); got != "fallback" {
		t.Fatalf("internal error shown: %q", got)
	}
	if got := publicMessage(userErr("The playlist is empty."), "fallback"); got != "The playlist is empty." {
		t.Fatalf("user message lost: %q", got)
	}
}

func TestImportedFoldersAreCheckedLikeBrowsing(t *testing.T) {
	h := newHarness(t)
	token := h.member("Mia")
	for _, uri := range []string{"http://192.0.2.1/folder", "mnt/INTERNAL/private"} {
		if r := h.post("/api/library/import", token, M{"uri": uri, "service": "tidal"}); r.Status != http.StatusBadRequest {
			t.Errorf("import of %q: %d %v", uri, r.Status, r.Body)
		}
	}
}

func TestAccountsGoOnlyToActivePeople(t *testing.T) {
	h := newHarness(t)
	h.personal("tidal")
	adminToken, _ := h.admin("Ada")
	_, profile := h.join("Gus")
	id := Str(profile, "id")
	if r := h.post("/api/admin/people/suspend", adminToken, M{"id": id}); r.Status != 200 {
		t.Fatalf("suspend: %v", r.Body)
	}
	if err := h.server.assignOwner("tidal", id); err == nil {
		t.Fatal("a suspended person was given an account")
	}
	if h.person(id).GetString(access.StatusField) != access.Suspended {
		t.Fatal("status")
	}
}
