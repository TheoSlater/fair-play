package devmock

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GoogleAccount is one made-up person in the mock account chooser.
type GoogleAccount struct {
	Sub, Email, Name, GivenName, FamilyName, HD string
	Cover                                       string // avatar artwork key
}

// GoogleAccounts are the chooser's people, one outside the workspace.
var GoogleAccounts = []GoogleAccount{
	{"dev-priya", "priya@example.com", "Priya Shah", "Priya", "Shah", "example.com", "low-tide"},
	{"dev-sam", "sam@example.com", "Sam Okafor", "Sam", "Okafor", "example.com", "blue-hour"},
	{"dev-visitor", "visitor@gmail.com", "A Visitor", "A", "Visitor", "", "fern-static"},
}

type googleGrant struct{ sub, nonce string }

var (
	googleMu     sync.Mutex
	googleCodes  = map[string]googleGrant{}
	googleTokens = map[string]string{} // access token -> sub
)

func randomToken(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func googleAccount(sub string) (GoogleAccount, bool) {
	for _, a := range GoogleAccounts {
		if a.Sub == sub {
			return a, true
		}
	}
	return GoogleAccount{}, false
}

// googleClaims is the profile as Google's /oauth2/v3/userinfo answers it
// (hd omitted outside a workspace). picture points at this mock.
func googleClaims(a GoogleAccount, origin string) map[string]any {
	claims := map[string]any{"sub": a.Sub, "email": a.Email, "name": a.Name, "given_name": a.GivenName,
		"family_name": a.FamilyName, "picture": origin + "/avatar/" + a.Sub, "email_verified": true}
	if a.HD != "" {
		claims["hd"] = a.HD
	}
	return claims
}

// GoogleIDToken is an unsigned ("alg": "none") JWT carrying claims.
func GoogleIDToken(claims map[string]any) string {
	encode := func(v any) string {
		data, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(data)
	}
	return encode(map[string]any{"alg": "none"}) + "." + encode(claims) + ".mock"
}

func sendText(w http.ResponseWriter, status int, body, contentType string) {
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(status)
	_, _ = w.Write([]byte(body))
}

// GoogleHandler serves a loopback stand-in for Google sign-in:
//
//	GET  /auth      account chooser (needs redirect_uri and state)
//	GET  /choose    issues a code and redirects (303) to redirect_uri
//	POST /token     code -> {access_token, token_type, expires_in, id_token}
//	GET  /userinfo  Bearer access token -> the account's userinfo claims
//	GET  /avatar/<sub>  generated PNG avatar
func GoogleHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := "http://" + r.Host
		if r.Method == http.MethodPost {
			_ = r.ParseForm()
			googleMu.Lock()
			grant, found := googleCodes[r.PostForm.Get("code")]
			delete(googleCodes, r.PostForm.Get("code"))
			googleMu.Unlock()
			account, known := googleAccount(grant.sub)
			if r.URL.Path != "/token" || !found || !known {
				sendText(w, 400, `{"error": "invalid_grant"}`, "application/json")
				return
			}
			access := randomToken(24)
			googleMu.Lock()
			googleTokens[access] = account.Sub
			googleMu.Unlock()
			claims := googleClaims(account, origin)
			claims["iss"], claims["aud"] = "https://accounts.google.com", r.PostForm.Get("client_id")
			claims["exp"] = float64(time.Now().Unix()) + 600
			if grant.nonce != "" {
				claims["nonce"] = grant.nonce
			}
			body, _ := json.Marshal(map[string]any{"access_token": access, "token_type": "Bearer", "expires_in": 3600,
				"id_token": GoogleIDToken(claims)})
			sendText(w, 200, string(body), "application/json")
			return
		}
		query := map[string]string{}
		for k, v := range r.URL.Query() {
			query[k] = v[0]
		}
		switch {
		case r.URL.Path == "/auth":
			back, state := query["redirect_uri"], query["state"]
			if back == "" || state == "" {
				sendText(w, 400, "Missing redirect_uri or state", "text/plain")
				return
			}
			var rows strings.Builder
			for _, a := range GoogleAccounts {
				values := url.Values{}
				for k, v := range query {
					values.Set(k, v)
				}
				values.Set("account", a.Sub)
				fmt.Fprintf(&rows, `<li><a href="/choose?%s">%s<br><small>%s</small></a></li>`,
					html.EscapeString(values.Encode()), html.EscapeString(a.Name), html.EscapeString(a.Email))
			}
			cancel := html.EscapeString(back + "?" + url.Values{"error": {"access_denied"}, "state": {state}}.Encode())
			sendText(w, 200, `<!doctype html><title>Choose an account (mock Google)</title>`+
				`<h1>Choose an account</h1><ul>`+rows.String()+`</ul><a href="`+cancel+`">Cancel</a>`, "text/html; charset=utf-8")
		case r.URL.Path == "/choose":
			if _, ok := googleAccount(query["account"]); !ok || query["redirect_uri"] == "" {
				sendText(w, 400, "Unknown account", "text/plain")
				return
			}
			code := randomToken(12)
			googleMu.Lock()
			googleCodes[code] = googleGrant{query["account"], query["nonce"]}
			googleMu.Unlock()
			target := query["redirect_uri"] + "?" + url.Values{"state": {query["state"]}, "code": {code}}.Encode()
			w.Header().Set("Location", target)
			sendText(w, 303, "", "text/html; charset=utf-8")
		case r.URL.Path == "/userinfo":
			token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			googleMu.Lock()
			sub, known := googleTokens[strings.TrimSpace(token)]
			googleMu.Unlock()
			account, _ := googleAccount(sub)
			if !ok || !known {
				w.Header().Set("WWW-Authenticate", `Bearer error="invalid_token"`)
				sendText(w, 401, `{"error": "invalid_token"}`, "application/json")
				return
			}
			body, _ := json.Marshal(googleClaims(account, origin))
			sendText(w, 200, string(body), "application/json")
		case strings.HasPrefix(r.URL.Path, "/avatar/"):
			account, ok := googleAccount(strings.TrimPrefix(r.URL.Path, "/avatar/"))
			if !ok {
				sendText(w, 404, "Not found", "text/plain")
				return
			}
			png := Artwork(account.Cover)
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Content-Length", strconv.Itoa(len(png)))
			_, _ = w.Write(png)
		default:
			sendText(w, 404, "Not found", "text/plain")
		}
	})
}

// StartGoogle serves GoogleHandler on addr. Point the app's auth, token and
// userinfo URLs at <URL>/auth, <URL>/token and <URL>/userinfo.
func StartGoogle(addr string) (*Server, error) { return serve(addr, GoogleHandler()) }
