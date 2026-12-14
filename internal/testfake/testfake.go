// Package testfake provides a fake Microsoft identity provider and a fake
// Graph for tests. Every value in it is invented. It is imported only by
// tests and never linked into the binary.
//
// The fake identity provider speaks plain HTTP on loopback. MSAL insists on
// https authorities, so the CLI hands MSAL an https URL and its identity HTTP
// client downgrades exactly that loopback host to http (see internal/auth).
// That path is only open with M365_AUTHORITY_HOST plus
// M365_ALLOW_CUSTOM_BASE=1, the same opt-in as a custom Graph base.
package testfake

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Invented identities.
const (
	TenantID = "00000000-0000-0000-0000-000000000001"
	UserOID  = "00000000-0000-0000-0000-000000000002"
	ClientID = "00000000-0000-0000-0000-000000000003"
	Username = "someone@example.com"
)

// IdP is a fake Microsoft identity platform.
type IdP struct {
	Server *httptest.Server

	mu         sync.Mutex
	username   string
	expiresIn  int
	consent    bool
	refreshErr string
	requests   []string
	issued     int
	latestRT   string
	staleRT    int
}

// NewIdP starts a fake identity provider. Access tokens live expiresIn
// seconds; MSAL refreshes tokens that expire within five minutes, so a small
// value makes every silent call a refresh.
func NewIdP(expiresIn int) *IdP {
	idp := &IdP{username: Username, expiresIn: expiresIn}
	idp.Server = httptest.NewServer(http.HandlerFunc(idp.serve))
	return idp
}

// Close stops the server.
func (i *IdP) Close() { i.Server.Close() }

// URL is the authority host, e.g. http://127.0.0.1:1234.
func (i *IdP) URL() string { return i.Server.URL }

// SetUsername changes who signs in next.
func (i *IdP) SetUsername(u string) { i.mu.Lock(); i.username = u; i.mu.Unlock() }

// SetConsentRequired makes the token endpoint answer AADSTS65001.
func (i *IdP) SetConsentRequired(v bool) { i.mu.Lock(); i.consent = v; i.mu.Unlock() }

// SetRefreshError makes refresh grants fail with the given AADSTS code.
func (i *IdP) SetRefreshError(code string) { i.mu.Lock(); i.refreshErr = code; i.mu.Unlock() }

// Requests returns "METHOD /path" for every request so far.
func (i *IdP) Requests() []string {
	i.mu.Lock()
	defer i.mu.Unlock()
	return append([]string(nil), i.requests...)
}

// Count returns how many requests contained substr.
func (i *IdP) Count(substr string) int {
	n := 0
	for _, r := range i.Requests() {
		if strings.Contains(r, substr) {
			n++
		}
	}
	return n
}

// StaleRefreshes counts refresh grants that presented a rotated-out token.
func (i *IdP) StaleRefreshes() int { i.mu.Lock(); defer i.mu.Unlock(); return i.staleRT }

func b64(v any) string {
	raw, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func (i *IdP) serve(w http.ResponseWriter, r *http.Request) {
	i.mu.Lock()
	i.requests = append(i.requests, r.Method+" "+r.URL.Path)
	i.mu.Unlock()

	// The CLI talks to us as https://<host>; everything we hand back has to
	// carry the same scheme and host or MSAL rejects it.
	base := "https://" + r.Host
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/"), "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	tenant, rest := parts[0], parts[1]
	switch rest {
	case "v2.0/.well-known/openid-configuration":
		auth := base + "/" + tenant
		writeJSON(w, 200, map[string]any{
			"authorization_endpoint":        auth + "/oauth2/v2.0/authorize",
			"token_endpoint":                auth + "/oauth2/v2.0/token",
			"device_authorization_endpoint": auth + "/oauth2/v2.0/devicecode",
			"issuer":                        base + "/{tenant}/v2.0",
			"response_types_supported":      []string{"code"},
		})
	case "oauth2/v2.0/devicecode":
		r.ParseForm()
		writeJSON(w, 200, map[string]any{
			"device_code":      "device-code-1",
			"user_code":        "TESTCODE1",
			"verification_uri": base + "/device",
			"expires_in":       900,
			"interval":         1,
			"message":          "To sign in, open " + base + "/device and enter the code TESTCODE1.",
		})
	case "oauth2/v2.0/authorize":
		// A real identity provider shows a sign-in page and then posts the
		// code to the redirect URI (response_mode=form_post). The fake
		// skips the page and answers with what the page would post, so a
		// test "browser" can deliver it (see Browser).
		q := r.URL.Query()
		writeJSON(w, 200, map[string]string{
			"action": q.Get("redirect_uri"), "code": "auth-code-1", "state": q.Get("state"),
			"response_mode": q.Get("response_mode"),
		})
	case "oauth2/v2.0/token":
		i.token(w, r, tenant)
	default:
		http.NotFound(w, r)
	}
}

func (i *IdP) token(w http.ResponseWriter, r *http.Request, tenant string) {
	r.ParseForm()
	i.mu.Lock()
	defer i.mu.Unlock()
	grant := r.Form.Get("grant_type")
	if i.consent {
		writeJSON(w, 400, map[string]any{
			"error":             "invalid_grant",
			"error_description": "AADSTS65001: The user or administrator has not consented to use the application.",
		})
		return
	}
	if grant == "refresh_token" {
		if i.refreshErr != "" {
			writeJSON(w, 400, map[string]any{
				"error":             "invalid_grant",
				"error_description": i.refreshErr + ": The refresh token has expired.",
			})
			return
		}
		if r.Form.Get("refresh_token") != i.latestRT {
			i.staleRT++
		}
	}
	i.issued++
	n := i.issued
	now := time.Now().Unix()
	idToken := b64(map[string]string{"alg": "none", "typ": "JWT"}) + "." + b64(map[string]any{
		"aud": r.Form.Get("client_id"), "iss": "https://" + r.Host + "/" + TenantID + "/v2.0",
		"iat": now, "nbf": now, "exp": now + 3600, "ver": "2.0",
		"tid": TenantID, "oid": UserOID, "sub": "subject-1",
		"preferred_username": i.username, "name": "Test User",
	}) + ".sig"
	i.latestRT = fmt.Sprintf("refresh-token-%d", n)
	writeJSON(w, 200, map[string]any{
		"token_type":     "Bearer",
		"scope":          r.Form.Get("scope"),
		"expires_in":     i.expiresIn,
		"ext_expires_in": i.expiresIn,
		"access_token":   fmt.Sprintf("access-token-%d", n),
		"refresh_token":  i.latestRT,
		"id_token":       idToken,
		"client_info":    b64(map[string]string{"uid": UserOID, "utid": TenantID}),
	})
}

// Browser plays the user's browser for the auth code flow: it opens the
// sign-in URL on the fake identity provider and posts the code back to
// MSAL's loopback listener, as the real sign-in page would. Use it as the
// OpenURL seam. Errors are reported through report.
func Browser(report func(error)) func(string) error {
	return func(u string) error {
		go func() {
			// The CLI hands out https URLs for the loopback fake.
			resp, err := http.Get(strings.Replace(u, "https://", "http://", 1))
			if err != nil {
				report(err)
				return
			}
			defer resp.Body.Close()
			var form map[string]string
			if err := json.NewDecoder(resp.Body).Decode(&form); err != nil {
				report(err)
				return
			}
			if form["response_mode"] != "form_post" {
				report(fmt.Errorf("unexpected response_mode %q", form["response_mode"]))
			}
			post, err := http.PostForm(form["action"], url.Values{"code": {form["code"]}, "state": {form["state"]}})
			if err != nil {
				report(err)
				return
			}
			post.Body.Close()
		}()
		return nil
	}
}

// Request is one request the fake Graph saw.
type Request struct {
	Method, Path, RawQuery string
	Authorization          string
	Prefer                 string
	Body                   string
	Header                 http.Header
}

// Graph is a fake Microsoft Graph. A handler set with SetHandler answers
// first; when it returns false the default routes answer.
type Graph struct {
	Server *httptest.Server

	mu       sync.Mutex
	handler  func(w http.ResponseWriter, r *http.Request) bool
	requests []Request

	// Mail state (mail.go).
	mail        map[string]*mailbox
	groups      map[string]bool
	uploads     map[string]*Upload
	uploadOrder []string
	uploadBox   map[string]*mailbox
	uploadBuf   map[string][]byte
	seq         int

	// Calendar, contacts and people state (calendar.go).
	cal       map[string]*calStore
	schedules map[string]Schedule
	contacts  []Contact
	people    []Person
}

// SetHandler installs (or with nil removes) the override handler.
func (g *Graph) SetHandler(h func(w http.ResponseWriter, r *http.Request) bool) {
	g.mu.Lock()
	g.handler = h
	g.mu.Unlock()
}

// NewGraph starts a fake Graph.
func NewGraph() *Graph {
	g := &Graph{}
	g.Server = httptest.NewServer(http.HandlerFunc(g.serve))
	return g
}

// Close stops the server.
func (g *Graph) Close() { g.Server.Close() }

// URL is the Graph root (without /v1.0).
func (g *Graph) URL() string { return g.Server.URL }

// Requests returns every request so far.
func (g *Graph) Requests() []Request {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]Request(nil), g.requests...)
}

// MeBody is the default answer of GET /v1.0/me.
const MeBody = `{"displayName":"Test User","userPrincipalName":"someone@example.com","mail":"someone@example.com","id":"00000000-0000-0000-0000-000000000002"}`

func (g *Graph) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	g.mu.Lock()
	g.requests = append(g.requests, Request{
		Method: r.Method, Path: r.URL.Path, RawQuery: r.URL.RawQuery,
		Authorization: r.Header.Get("Authorization"), Prefer: r.Header.Get("Prefer"),
		Body: string(body), Header: r.Header.Clone(),
	})
	h := g.handler
	g.mu.Unlock()
	if h != nil && h(w, r) {
		return
	}
	if r.Method == "POST" && r.URL.Path == "/v1.0/$batch" {
		g.serveBatch(w, r, body)
		return
	}
	g.mu.Lock()
	handled := g.serveMail(w, r, body) || g.serveCalendar(w, r, body)
	g.mu.Unlock()
	if handled {
		return
	}
	switch {
	case r.Method == "GET" && r.URL.Path == "/v1.0/me":
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(MeBody))
	case r.Method == "GET" && r.URL.Path == "/v1.0/me/mailFolders":
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"value":[{"id":"folder-1","displayName":"Inbox"}]}`))
	default:
		writeJSON(w, 404, map[string]any{"error": map[string]string{
			"code": "ErrorItemNotFound", "message": "The specified object was not found in the store.",
		}})
	}
}

// serveBatch answers a JSON batch by running every item through serve, so
// items are recorded and answered like single requests. At most 20 items.
func (g *Graph) serveBatch(w http.ResponseWriter, r *http.Request, body []byte) {
	var in struct {
		Requests []struct {
			ID      string            `json:"id"`
			Method  string            `json:"method"`
			URL     string            `json:"url"`
			Body    json.RawMessage   `json:"body"`
			Headers map[string]string `json:"headers"`
		} `json:"requests"`
	}
	if json.Unmarshal(body, &in) != nil || len(in.Requests) == 0 || len(in.Requests) > 20 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		w.Write([]byte(`{"error":{"code":"BadRequest","message":"invalid batch"}}`))
		return
	}
	var out []map[string]any
	for _, it := range in.Requests {
		var rd io.Reader
		if len(it.Body) > 0 {
			rd = bytes.NewReader(it.Body)
		}
		sub := httptest.NewRequest(it.Method, "/v1.0"+it.URL, rd)
		sub.Header.Set("Authorization", r.Header.Get("Authorization"))
		for k, v := range it.Headers {
			sub.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		g.serve(rec, sub)
		item := map[string]any{"id": it.ID, "status": rec.Code}
		hs := map[string]string{}
		for k := range rec.Header() {
			hs[k] = rec.Header().Get(k)
		}
		item["headers"] = hs
		if b := rec.Body.Bytes(); len(b) > 0 {
			var v any
			if json.Unmarshal(b, &v) == nil {
				item["body"] = v
			}
		}
		out = append(out, item)
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"responses": out})
}
