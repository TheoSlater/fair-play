package jukebox

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"testing"

	"github.com/pocketbase/dbx"
)

func TestGuestJoinsRenamesAndSignsInKeepingHistory(t *testing.T) {
	h := newHarness(t)
	token, profile := h.join("  Jensen <b>side</b> piece ")
	if Str(profile, "name") != "Jensen side piece" || !Bool(profile, "guest") || token == "" {
		t.Fatalf("join: %v", profile)
	}
	id := Str(profile, "id")
	renamed := h.post("/api/join", token, M{"name": "Jensen’s side piece"})
	if Str(renamed.Body, "id") != id || Str(renamed.Body, "name") != "Jensen’s side piece" {
		t.Fatalf("rename: %v", renamed.Body)
	}
	if r := h.post("/api/request", token, M{"track": track}); r.Status != 200 {
		t.Fatalf("request: %d %v", r.Status, r.Body)
	}

	signed := h.signIn(token, "dev-priya")
	if signed.Status != 200 {
		t.Fatalf("sign in: %d %v", signed.Status, signed.Body)
	}
	newToken := Str(signed.Body, "token")
	me := h.post("/api/me", newToken, M{})
	if Str(me.Body, "id") != id || Bool(me.Body, "guest") || Str(me.Body, "name") != "Jensen’s side piece" ||
		Str(me.Body, "fullName") != "Priya Shah" || Str(me.Body, "email") != "priya@example.com" {
		t.Fatalf("me after sign in: %v", me.Body)
	}
	queue := h.get("/api/queue", "")
	who := Obj(Obj(queue.Body, "people"), id)
	if Str(who, "fullName") != "Priya Shah" || Bool(who, "guest") || Has(who, "email") {
		t.Fatalf("queue people: %v", Obj(queue.Body, "people"))
	}
	if len(List(queue.Body, "queue")) != 1 {
		t.Fatalf("queue kept the request: %v", queue.Body["queue"])
	}
}

func TestSecondBrowserBecomesTheSamePersonAndBringsGuestRequests(t *testing.T) {
	h := newHarness(t)
	first, profile := h.join("Priya")
	if r := h.signIn(first, "dev-priya"); r.Status != 200 {
		t.Fatalf("first sign in: %d %v", r.Status, r.Body)
	}
	second, guest := h.join("Laptop")
	if r := h.post("/api/request", second, M{"track": track}); r.Status != 200 {
		t.Fatalf("guest request: %v", r.Body)
	}
	signed := h.signIn(second, "dev-priya")
	if Str(Obj(signed.Body, "record"), "id") != Str(profile, "id") {
		t.Fatalf("second browser became %v, want %s", signed.Body["record"], Str(profile, "id"))
	}
	queue := h.get("/api/queue", "")
	items := List(queue.Body, "queue")
	if len(items) != 1 || Str(items[0].(M), "person") != Str(profile, "id") {
		t.Fatalf("guest %s request should follow to the account: %v", Str(guest, "id"), items)
	}
}

func TestSignedInPersonCannotLinkASecondGoogleAccount(t *testing.T) {
	h := newHarness(t)
	token, profile := h.join("Priya")
	signed := h.signIn(token, "dev-priya")
	sam := h.signIn(Str(signed.Body, "token"), "dev-sam")
	if sam.Status != 200 || Str(Obj(sam.Body, "record"), "id") == Str(profile, "id") {
		t.Fatalf("Sam must get their own account: %d %v", sam.Status, sam.Body)
	}
	if name := Str(Obj(sam.Body, "record"), "name"); name != "Sam" {
		t.Fatalf("new account is named from given_name: %q", name)
	}
}

func TestRejectsOtherDomains(t *testing.T) {
	h := newHarness(t)
	token, profile := h.join("Visitor")
	r := h.signIn(token, "dev-visitor")
	if r.Status != http.StatusForbidden || Str(r.Body, "code") != "domain" {
		t.Fatalf("visitor: %d %v", r.Status, r.Body)
	}
	me := h.post("/api/me", token, M{})
	if !Bool(me.Body, "guest") || Str(me.Body, "id") != Str(profile, "id") {
		t.Fatalf("still the guest: %v", me.Body)
	}
}

func TestSignInIsOffWithoutConfiguration(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Google = GoogleConfig{} })
	methods := h.get("/api/collections/people/auth-methods", "")
	if len(List(Obj(methods.Body, "oauth2"), "providers")) != 0 || Bool(Obj(methods.Body, "password"), "enabled") {
		t.Fatalf("auth methods: %v", methods.Body)
	}
	if Bool(h.get("/api/queue", "").Body, "googleSignIn") {
		t.Fatal("queue says sign-in is on")
	}
}

func TestNeedsAPersonAndThePageOrigin(t *testing.T) {
	h := newHarness(t)
	if r := h.post("/api/me", "", M{}); r.Status != 400 || Str(r.Body, "error") != "Add your name first." {
		t.Fatalf("me without a person: %d %v", r.Status, r.Body)
	}
	if r := h.post("/api/request", "", M{"track": track}); r.Status != 400 {
		t.Fatalf("request without a person: %d", r.Status)
	}
	if r := h.post("/api/join", "", M{"name": " "}); Str(r.Body, "error") != "Enter your name." {
		t.Fatalf("empty name: %v", r.Body)
	}
	token, _ := h.join("Alex")
	if r := h.do(http.MethodPost, "/api/me", token, M{}, "Origin", "https://evil.example"); r.Status != 403 {
		t.Fatalf("foreign origin: %d", r.Status)
	}
	if r := h.do(http.MethodPost, "/api/me", token, M{}, "Origin", h.http.URL); r.Status != 200 {
		t.Fatalf("page origin: %d %v", r.Status, r.Body)
	}
	if r := h.do(http.MethodPost, "/api/me", token, M{}, "Content-Type", "text/plain"); r.Status != 415 {
		t.Fatalf("not JSON: %d", r.Status)
	}
	// PocketBase's own record API never exposes people.
	if r := h.get("/api/collections/people/records", token); len(List(r.Body, "items")) != 0 {
		t.Fatalf("people listed: %v", r.Body)
	}
}

func TestLegacyBrowserTokenIsExchanged(t *testing.T) {
	h := newHarness(t)
	_, profile := h.join("Old timer")
	legacy := "a-browser-token-from-the-python-server"
	sum := sha256.Sum256([]byte(legacy))
	if _, err := h.app.DB().NewQuery(`INSERT INTO legacy_devices (token, person) VALUES ({:token}, {:person})`).
		Bind(dbx.Params{"token": hex.EncodeToString(sum[:]), "person": Str(profile, "id")}).Execute(); err != nil {
		t.Fatal(err)
	}
	me := h.post("/api/me", "", M{"token": legacy})
	if me.Status != 200 || Str(me.Body, "id") != Str(profile, "id") || Str(me.Body, "token") == "" {
		t.Fatalf("legacy exchange: %d %v", me.Status, me.Body)
	}
	if again := h.post("/api/me", Str(me.Body, "token"), M{}); Str(again.Body, "id") != Str(profile, "id") {
		t.Fatalf("exchanged token: %v", again.Body)
	}
	if wrong := h.post("/api/me", "", M{"token": "not-the-right-browser-token"}); wrong.Status != 400 {
		t.Fatalf("unknown legacy token: %d", wrong.Status)
	}
}
