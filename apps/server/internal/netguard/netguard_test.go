package netguard

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestCheck(t *testing.T) {
	strict, lenient := Policy{}, Policy{AllowPrivate: true}
	for _, tc := range []struct {
		ip              string
		strict, lenient bool
	}{
		{"93.184.216.34", true, true},
		{"2606:4700::1111", true, true},
		{"10.0.0.5", false, true},
		{"192.168.1.20", false, true},
		{"172.16.3.4", false, true},
		{"100.64.1.1", false, true},
		{"fd00::1", false, true},
		{"127.0.0.1", false, false},
		{"::1", false, false},
		{"::ffff:127.0.0.1", false, false},
		{"169.254.169.254", false, false}, // cloud metadata
		{"fe80::1", false, false},
		{"0.0.0.0", false, false},
		{"0.1.2.3", false, false},
		{"224.0.0.1", false, false},
		{"255.255.255.255", false, false},
	} {
		ip := netip.MustParseAddr(tc.ip)
		if got := strict.Check(ip) == nil; got != tc.strict {
			t.Errorf("strict %s: allowed=%v", tc.ip, got)
		}
		if got := lenient.Check(ip) == nil; got != tc.lenient {
			t.Errorf("private allowed %s: allowed=%v", tc.ip, got)
		}
	}
}

// The check runs on the address dialled, so a name that resolves to loopback
// (as a rebinding name does on its second answer) never connects.
func TestClientRefusesLoopbackByNameAndAddress(t *testing.T) {
	hits := 0
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits++ }))
	defer fake.Close()
	u, _ := url.Parse(fake.URL)
	client := Policy{AllowPrivate: true}.Client()
	for _, target := range []string{fake.URL, "http://localhost:" + u.Port()} {
		_, err := client.Get(target)
		if err == nil || !errors.Is(err, ErrRefused) {
			t.Fatalf("%s: %v", target, err)
		}
	}
	if hits != 0 {
		t.Fatalf("reached the loopback server %d times", hits)
	}
	if err := (Policy{}).Resolve(context.Background(), "localhost"); err == nil {
		t.Fatal("resolve allowed localhost")
	}
}

func TestClientRefusesRedirects(t *testing.T) {
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
	}))
	defer fake.Close()
	defer AllowDial(strings.TrimPrefix(fake.URL, "http://"))()
	_, err := Policy{}.Client().Get(fake.URL)
	if !errors.Is(err, ErrRedirect) {
		t.Fatalf("redirect followed or wrong error: %v", err)
	}
}
