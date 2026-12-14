package api

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fake struct {
	srv   *httptest.Server
	mu    sync.Mutex
	reqs  []*http.Request
	reply func(n int, w http.ResponseWriter, r *http.Request)
}

func newFake(t *testing.T, reply func(n int, w http.ResponseWriter, r *http.Request)) *fake {
	f := &fake{reply: reply}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, r)
		n := len(f.reqs)
		reply := f.reply
		f.mu.Unlock()
		reply(n, w, r)
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fake) count() int { f.mu.Lock(); defer f.mu.Unlock(); return len(f.reqs) }

func (f *fake) last() *http.Request { f.mu.Lock(); defer f.mu.Unlock(); return f.reqs[len(f.reqs)-1] }

func graphErr(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": "invented"}})
}

type sleeper struct {
	mu    sync.Mutex
	waits []time.Duration
}

func (s *sleeper) sleep(d time.Duration) { s.mu.Lock(); s.waits = append(s.waits, d); s.mu.Unlock() }

func client(t *testing.T, f *fake) (*Client, *sleeper) {
	s := &sleeper{}
	return &Client{
		BaseURL:         f.srv.URL + "/v1.0",
		AllowCustomBase: true,
		TokenSource:     func(context.Context) (string, error) { return "test-token", nil },
		Lang:            "en",
		Timezone:        "Europe/Zurich",
		Sleep:           s.sleep,
		Throttle:        &Throttle{Path: filepath.Join(t.TempDir(), "throttle.json")},
	}, s
}

func asErr(t *testing.T, err error) *Error {
	t.Helper()
	var e *Error
	if !errors.As(err, &e) {
		t.Fatalf("want *Error, got %T %v", err, err)
	}
	return e
}

func TestHeaders(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) })
	c, _ := client(t, f)
	_, err := c.Do(context.Background(), Request{Method: "GET", Path: "/me/events", Calendar: true,
		Prefer:  []string{`outlook.body-content-type="text"`},
		Headers: http.Header{"Authorization": {"Bearer evil"}, "Prefer": {"x"}, "X-Extra": {"1"}}})
	if err != nil {
		t.Fatal(err)
	}
	r := f.last()
	if r.Header.Get("Authorization") != "Bearer test-token" {
		t.Fatalf("Authorization %q", r.Header.Get("Authorization"))
	}
	want := `IdType="ImmutableId", outlook.timezone="Europe/Zurich", outlook.body-content-type="text"`
	if r.Header.Get("Prefer") != want {
		t.Fatalf("Prefer %q", r.Header.Get("Prefer"))
	}
	if r.Header.Get("X-Extra") != "1" || r.URL.Path != "/v1.0/me/events" {
		t.Fatal("extra header and path")
	}
}

func TestProxyModeSendsNoAuthorization(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) { w.Write([]byte(`{}`)) })
	called := false
	c := &Client{BaseURL: f.srv.URL + "/v1.0", Proxy: true, Lang: "en",
		TokenSource: func(context.Context) (string, error) { called = true; return "x", nil }}
	if _, err := c.Do(context.Background(), Request{Method: "GET", Path: "/me"}); err != nil {
		t.Fatal(err)
	}
	if f.last().Header.Get("Authorization") != "" || called {
		t.Fatal("proxy mode must never send or fetch a token")
	}
	c.BaseURL = ""
	if e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"}))); e.Kind != KindAuth {
		t.Fatalf("no M365_URL: %v", e)
	}
}

func mustErr(_ *Response, err error) error { return err }

func TestBaseConfinement(t *testing.T) {
	cases := []struct {
		base   string
		allow  bool
		wantOK bool
	}{
		{"https://graph.microsoft.com/v1.0", false, true},
		{"https://GRAPH.microsoft.com/v1.0", false, true},
		{"https://evil.example.com/v1.0", false, false},
		{"https://evil.example.com/v1.0", true, true},
		{"http://graph.microsoft.com/v1.0", false, false},
		{"http://evil.example.com", true, false},
		{"http://127.0.0.1:8080", true, true},
		{"http://localhost:8080", true, true},
		{"http://[::1]:8080", true, true},
		{"http://127.0.0.1:8080", false, false},
		{"::nope", true, false},
	}
	for _, tc := range cases {
		err := CheckBase("en", tc.base, GraphHost, tc.allow)
		if (err == nil) != tc.wantOK {
			t.Errorf("%s allow=%v: %v", tc.base, tc.allow, err)
		}
		if err != nil && err.Kind != KindUsage {
			t.Errorf("%s: kind %s", tc.base, err.Kind)
		}
	}
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {})
	c, _ := client(t, f)
	c.AllowCustomBase = false
	if e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"}))); e.Kind != KindUsage || !strings.Contains(e.Message, "M365_ALLOW_CUSTOM_BASE") {
		t.Fatalf("custom base: %v", e)
	}
	if f.count() != 0 {
		t.Fatal("nothing may be sent")
	}
}

func TestRedirectRefused(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://elsewhere.example.com/x", http.StatusFound)
	})
	c, _ := client(t, f)
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/messages", Body: []byte("{}")})))
	if e.Kind != KindValidation || e.Status != 302 || !strings.Contains(e.Message, "elsewhere.example.com") {
		t.Fatalf("redirect: %v", e)
	}
	if f.count() != 1 {
		t.Fatal("redirect must not be followed or retried")
	}
}

func TestRetryAfterThenSuccess(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "2")
			graphErr(w, 429, "ApplicationThrottled")
			return
		}
		w.Write([]byte(`{"ok":true}`))
	})
	c, s := client(t, f)
	resp, err := c.Do(context.Background(), Request{Method: "POST", Path: "/me/messages", Body: []byte("{}")})
	if err != nil || !strings.Contains(string(resp.Body), "ok") {
		t.Fatalf("%v %v", resp, err)
	}
	if len(s.waits) != 1 || s.waits[0] < 2*time.Second || s.waits[0] > 2500*time.Millisecond {
		t.Fatalf("waits %v: Retry-After plus jitter", s.waits)
	}
}

func TestRateLimitedAfterAttemptsAndRemembered(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "5")
		graphErr(w, 429, "ApplicationThrottled")
	})
	c, s := client(t, f)
	now := time.Now()
	c.Now = func() time.Time { return now }
	c.Throttle.Now = c.Now
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me/messages"})))
	if e.Kind != KindRateLimited || e.Status != 429 {
		t.Fatalf("got %v", e)
	}
	if f.count() != 3 || len(s.waits) != 2 {
		t.Fatalf("3 attempts, 2 waits; got %d, %v", f.count(), s.waits)
	}
	if u := c.Throttle.Until("|me"); !u.After(now) {
		t.Fatal("the throttle must be remembered")
	}
	// A second process (fresh client, same state dir) fails fast.
	c2, _ := client(t, f)
	c2.Throttle = &Throttle{Path: c.Throttle.Path}
	e = asErr(t, mustErr(c2.Do(context.Background(), Request{Method: "GET", Path: "/me/messages"})))
	if e.Kind != KindRateLimited || e.Status != 0 || f.count() != 3 {
		t.Fatalf("fast fail: %v, requests %d", e, f.count())
	}
	// Another mailbox is not affected.
	if _, err := c2.Do(context.Background(), Request{Method: "GET", Path: "/users/office@example.com/messages"}); asErr(t, err).Kind != KindRateLimited || f.count() != 6 {
		t.Fatal("other mailbox must still be tried")
	}
}

func TestLongRetryAfterFailsImmediately(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "600")
		graphErr(w, 429, "ApplicationThrottled")
	})
	c, s := client(t, f)
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	if e.Kind != KindRateLimited || f.count() != 1 || len(s.waits) != 0 {
		t.Fatalf("a wait above 60s is not sat out: %v %d %v", e, f.count(), s.waits)
	}
}

func TestBudget(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "50")
		graphErr(w, 429, "ApplicationThrottled")
	})
	c, s := client(t, f)
	c.RetryBudget = 60 * time.Second
	asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	if f.count() != 2 || len(s.waits) != 1 {
		t.Fatalf("budget: %d requests, waits %v", f.count(), s.waits)
	}
}

func TestServiceUnavailableWithRetryAfterRetriesWrites(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			w.Header().Set("Retry-After", "1")
			graphErr(w, 503, "ServiceUnavailable")
			return
		}
		w.WriteHeader(201)
	})
	c, _ := client(t, f)
	if _, err := c.Do(context.Background(), Request{Method: "POST", Path: "/me/messages", Body: []byte("{}")}); err != nil {
		t.Fatal(err)
	}
}

func TestReadsRetryServerErrorsWritesDoNot(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) { graphErr(w, 500, "InternalServerError") })
	c, _ := client(t, f)
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	if e.Kind != KindServer || f.count() != 3 {
		t.Fatalf("read: %v after %d", e, f.count())
	}
	e = asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/sendMail", Body: []byte("{}")})))
	if e.Kind != KindOutcomeUnknown || f.count() != 4 {
		t.Fatalf("write: %v after %d", e, f.count())
	}
	f.mu.Lock()
	f.reply = func(n int, w http.ResponseWriter, r *http.Request) { graphErr(w, 503, "ServiceUnavailable") }
	f.mu.Unlock()
	e = asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/messages", Body: []byte("{}")})))
	if e.Kind != KindOutcomeUnknown || f.count() != 5 {
		t.Fatalf("write 503 without Retry-After: %v after %d", e, f.count())
	}
}

// A connection that dies after the request went out: a read is retried, a
// write is outcome_unknown and never replayed.
func TestConnectionDropAfterSend(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	defer srv.Close()
	f := &fake{srv: srv}
	c, _ := client(t, f)
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/sendMail", Body: []byte("{}")})))
	if h := atomic.LoadInt32(&hits); e.Kind != KindOutcomeUnknown || h != 1 {
		t.Fatalf("write: %v, hits %d", e, h)
	}
	e = asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	if h := atomic.LoadInt32(&hits); e.Kind != KindTransport || h != 4 {
		t.Fatalf("read: %v, hits %d", e, h)
	}
}

func TestDialFailureIsTransportEvenForWrites(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	c := &Client{BaseURL: "http://" + addr, AllowCustomBase: true, Lang: "en", Sleep: func(time.Duration) {},
		TokenSource: func(context.Context) (string, error) { return "t", nil }}
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/sendMail"})))
	if e.Kind != KindTransport {
		t.Fatalf("dial failure: %v", e)
	}
}

func TestErrorMapping(t *testing.T) {
	cases := []struct {
		status int
		code   string
		path   string
		kind   string
		msg    string
	}{
		{401, "InvalidAuthenticationToken", "/me", KindAuth, "auth login"},
		{403, "ErrorAccessDenied", "/me", KindForbidden, "auth status"},
		{403, "ErrorGroupIsUsedInNonGroupURI", "/users/team@example.com/messages", KindForbidden, "Microsoft 365 group, not a shared mailbox"},
		{404, "ErrorItemNotFound", "/users/office@example.com/mailFolders/inbox/messages", KindNotFound, "propagating (up to 60 minutes)"},
		{404, "ErrorItemNotFound", "/me/messages/x", KindNotFound, "not found"},
		{410, "", "/me/messages/x", KindNotFound, "not found"},
		{412, "ErrorIrresolvableConflict", "/me/events/x", KindConflict, "changed since"},
		{400, "ErrorInvalidRequest", "/me/messages", KindValidation, "rejected"},
		{405, "", "/me", KindValidation, "rejected"},
	}
	for _, tc := range cases {
		f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
			if tc.code == "" {
				w.WriteHeader(tc.status)
				return
			}
			graphErr(w, tc.status, tc.code)
		})
		c, _ := client(t, f)
		e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "PATCH", Path: tc.path, Body: []byte("{}")})))
		if e.Kind != tc.kind || e.Status != tc.status || !strings.Contains(e.Message, tc.msg) {
			t.Errorf("%d %s %s: %+v", tc.status, tc.code, tc.path, e)
		}
		if strings.Contains(e.Message, "@example.com") {
			t.Errorf("message leaks an address: %q", e.Message)
		}
		if tc.code != "" {
			d, _ := e.Details.(map[string]any)
			if d == nil || d["error"].(map[string]any)["code"] != tc.code {
				t.Errorf("details %v", e.Details)
			}
		}
	}
}

func TestProxy401Message(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	c := &Client{BaseURL: f.srv.URL, Proxy: true, Lang: "en"}
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	if e.Kind != KindAuth || !strings.Contains(e.Message, "proxy") {
		t.Fatalf("%v", e)
	}
}

func TestTokenSourceErrors(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {})
	c, _ := client(t, f)
	c.TokenSource = func(context.Context) (string, error) { return "", New(KindConsentRequired, "x") }
	if e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"}))); e.Kind != KindConsentRequired {
		t.Fatalf("kind kept: %v", e)
	}
	c.TokenSource = func(context.Context) (string, error) { return "", errors.New("boom") }
	if e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"}))); e.Kind != KindAuth {
		t.Fatalf("plain error becomes auth: %v", e)
	}
	c.TokenSource = nil
	if e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"}))); e.Kind != KindAuth {
		t.Fatalf("no source: %v", e)
	}
	if f.count() != 0 {
		t.Fatal("nothing sent without a token")
	}
}

// At most two requests per mailbox are in flight; another mailbox has its
// own two.
func TestConcurrencyCap(t *testing.T) {
	var inflight, maxMe, maxOther int32
	release := make(chan struct{})
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		v := atomic.AddInt32(&inflight, 1)
		target := &maxMe
		if strings.HasPrefix(r.URL.Path, "/v1.0/users/") {
			target = &maxOther
		}
		for {
			m := atomic.LoadInt32(target)
			if v <= m || atomic.CompareAndSwapInt32(target, m, v) {
				break
			}
		}
		<-release
		atomic.AddInt32(&inflight, -1)
		w.Write([]byte(`{}`))
	})
	c, _ := client(t, f)
	var wg sync.WaitGroup
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			path := "/me/messages"
			if i%2 == 1 {
				path = "/users/office@example.com/messages"
			}
			c.Do(context.Background(), Request{Method: "GET", Path: path})
		}()
	}
	deadline := time.Now().Add(2 * time.Second)
	for f.count() < 4 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	if f.count() != 4 {
		t.Fatalf("in flight %d, want 4 (2 per mailbox)", f.count())
	}
	close(release)
	wg.Wait()
	if f.count() != 6 {
		t.Fatalf("total %d", f.count())
	}
}

func TestCancelledContext(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {})
	c, _ := client(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := asErr(t, mustErr(c.Do(ctx, Request{Method: "POST", Path: "/me/sendMail"})))
	if e.Kind != KindTransport || f.count() != 0 {
		t.Fatalf("%v %d", e, f.count())
	}
}

func TestMailboxKey(t *testing.T) {
	for in, want := range map[string]string{
		"/me/messages":                           "me",
		"/users/Office@Example.com/messages":     "office@example.com",
		"/users/office%40example.com/messages?x": "office@example.com",
		"/users/x":                               "x",
	} {
		if got := MailboxKey(in); got != want {
			t.Errorf("%s -> %s", in, got)
		}
	}
}

func TestRetryAfterParsing(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	h := http.Header{}
	if retryAfter(h, now, time.Second) != time.Second {
		t.Fatal("fallback")
	}
	h.Set("Retry-After", "7")
	if retryAfter(h, now, time.Second) != 7*time.Second {
		t.Fatal("seconds")
	}
	h.Set("Retry-After", now.Add(30*time.Second).Format(http.TimeFormat))
	if retryAfter(h, now, time.Second) != 30*time.Second {
		t.Fatal("http date")
	}
	h.Set("Retry-After", "soon")
	if retryAfter(h, now, 3*time.Second) != 3*time.Second {
		t.Fatal("garbage")
	}
}

func TestErrorJSONShape(t *testing.T) {
	raw, _ := json.Marshal(&Error{Kind: KindUsage, Message: "m"})
	if string(raw) != `{"kind":"usage","error":"m","details":null}` {
		t.Fatalf("no status: %s", raw)
	}
	raw, _ = json.Marshal(&Error{Kind: KindNotFound, Message: "m", Status: 404, Details: map[string]int{"a": 1}})
	if string(raw) != `{"kind":"not_found","error":"m","status":404,"details":{"a":1}}` {
		t.Fatalf("with status: %s", raw)
	}
	for _, k := range Kinds {
		want := 1
		if k == KindUsage || k == KindRefused {
			want = 2
		}
		if (&Error{Kind: k}).ExitCode() != want {
			t.Errorf("%s exit code", k)
		}
	}
}

func TestThrottleExpires(t *testing.T) {
	now := time.Now()
	th := &Throttle{Path: filepath.Join(t.TempDir(), "t.json"), Now: func() time.Time { return now }}
	th.Remember("me", now.Add(10*time.Second))
	if th.Until("me").IsZero() || len(th.Active()) != 1 {
		t.Fatal("active")
	}
	now = now.Add(time.Minute)
	if !th.Until("me").IsZero() || len(th.Active()) != 0 {
		t.Fatal("expired")
	}
	var nilT *Throttle
	if !nilT.Until("me").IsZero() {
		t.Fatal("nil throttle")
	}
	nilT.Remember("me", now)
}

func TestWriteServiceUnavailable(t *testing.T) {
	// Without Retry-After a 503 on a write proves nothing: outcome unknown.
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) { graphErr(w, 503, "ServiceUnavailable") })
	c, _ := client(t, f)
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/messages", Body: []byte("{}")})))
	if e.Kind != KindOutcomeUnknown || f.count() != 1 {
		t.Fatalf("503 without Retry-After: %v after %d", e, f.count())
	}
	// With Retry-After the server says "not applied, wait": after the budget
	// that is rate_limited, for writes and reads alike.
	f2 := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "1")
		graphErr(w, 503, "ServiceUnavailable")
	})
	c2, _ := client(t, f2)
	for _, m := range []string{"POST", "GET"} {
		e = asErr(t, mustErr(c2.Do(context.Background(), Request{Method: m, Path: "/users/x" + m + "@example.com/messages", Body: []byte("{}")})))
		if e.Kind != KindRateLimited || e.Status != 503 {
			t.Fatalf("%s 503 with Retry-After after budget: %v", m, e)
		}
	}
}

// The throttle memory is per account: one account's throttle does not block
// another account's own mailbox.
func TestThrottleScopedPerAccount(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer token-a" {
			w.Header().Set("Retry-After", "30")
			graphErr(w, 429, "ApplicationThrottled")
			return
		}
		w.Write([]byte(`{}`))
	})
	a, _ := client(t, f)
	a.ThrottleScope = "account-a"
	a.TokenSource = func(context.Context) (string, error) { return "token-a", nil }
	a.MaxWait = time.Second
	if asErr(t, mustErr(a.Do(context.Background(), Request{Method: "GET", Path: "/me"}))).Kind != KindRateLimited {
		t.Fatal("a is throttled")
	}
	b, _ := client(t, f)
	b.Throttle = &Throttle{Path: a.Throttle.Path}
	b.ThrottleScope = "account-b"
	if _, err := b.Do(context.Background(), Request{Method: "GET", Path: "/me"}); err != nil {
		t.Fatalf("b must not inherit a's throttle: %v", err)
	}
	a2, _ := client(t, f)
	a2.Throttle = &Throttle{Path: a.Throttle.Path}
	a2.ThrottleScope = "account-a"
	n := f.count()
	if asErr(t, mustErr(a2.Do(context.Background(), Request{Method: "GET", Path: "/me"}))).Kind != KindRateLimited || f.count() != n {
		t.Fatal("a fails fast")
	}
	if active := a.Throttle.Active(); len(active) != 1 {
		t.Fatalf("one key: %v", active)
	} else {
		for k := range active {
			if k != "account-a|me" {
				t.Fatalf("key %q", k)
			}
		}
	}
}

func TestTransportMessageHasNoQuery(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		hj, _ := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		conn.Close()
	}))
	defer srv.Close()
	c, _ := client(t, &fake{srv: srv})
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me/messages",
		Query: map[string][]string{"$search": {"secret words"}}})))
	if strings.Contains(e.Message, "secret") || strings.Contains(e.Message, "search") || strings.Contains(e.Message, "127.0.0.1") {
		t.Fatalf("message leaks the URL: %q", e.Message)
	}
}

func TestRedactionInDetailsAndLocation(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 1 {
			graphErr2(w, 400, "ErrorInvalidRecipients", "Recipient someone@example.com is invalid")
			return
		}
		http.Redirect(w, r, "https://elsewhere.example.com/path?token=abc", http.StatusFound)
	})
	c, _ := client(t, f)
	e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	raw, _ := json.Marshal(e.Details)
	if strings.Contains(string(raw), "someone@example.com") || !strings.Contains(string(raw), "ErrorInvalidRecipients") {
		t.Fatalf("details %s", raw)
	}
	e = asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"})))
	if strings.Contains(e.Message, "token=abc") || !strings.Contains(e.Message, "elsewhere.example.com/path") {
		t.Fatalf("location %q", e.Message)
	}
}

func graphErr2(w http.ResponseWriter, status int, code, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": msg}})
}

func TestUserinfoRefused(t *testing.T) {
	if CheckBase("en", "https://user:pw@example.com", "example.com", false) == nil {
		t.Fatal("userinfo in base")
	}
	c := &Client{BaseURL: "http://user:pw@127.0.0.1:1", Proxy: true, Lang: "en"}
	if e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "GET", Path: "/me"}))); e.Kind != KindUsage || strings.Contains(e.Message, "pw") {
		t.Fatalf("proxy userinfo: %v", e)
	}
}

// A 409 names a folder only when Graph says the folder exists; a duplicate
// category (CategoryNameExists, measured) gets a neutral text.
func TestConflictText(t *testing.T) {
	for code, folder := range map[string]bool{"ErrorFolderExists": true, "CategoryNameExists": false} {
		f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(409)
			w.Write([]byte(`{"error":{"code":"` + code + `","message":"invented"}}`))
		})
		c, _ := client(t, f)
		e := asErr(t, mustErr(c.Do(context.Background(), Request{Method: "POST", Path: "/me/outlook/masterCategories"})))
		if e.Kind != KindConflict || strings.Contains(e.Message, "folder") != folder {
			t.Fatalf("%s: %+v", code, e)
		}
	}
}
