// Package api is the Microsoft Graph client. It owns the credential
// confinement (which hosts may see the token), the retry and throttling
// policy, the per-mailbox concurrency cap and the mapping of HTTP answers to
// error kinds.
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/i18n"
	"github.com/wir-drei-digital/m365-cli/internal/log"
)

// GraphHost is the only host that receives the token without opt-in.
const GraphHost = "graph.microsoft.com"

// MaxConcurrentPerMailbox caps parallel requests per mailbox per process.
// Outlook allows 4 per app and mailbox; 2 leaves room for a second process.
const MaxConcurrentPerMailbox = 2

// Client performs Graph requests.
type Client struct {
	BaseURL string
	// Proxy selects proxy mode: no Authorization header is ever sent and
	// TokenSource is never called.
	Proxy           bool
	AllowCustomBase bool
	// TokenSource returns the bearer token for one attempt. Errors that are
	// *Error keep their kind; anything else becomes kind auth.
	TokenSource func(context.Context) (string, error)
	Lang        string
	Timezone    string
	UserAgent   string

	Timeout     time.Duration // per attempt; default 30s
	RetryBudget time.Duration // total wait for 429/503; default 90s
	MaxWait     time.Duration // longest single wait; default 60s
	MaxAttempts int           // default 3
	HTTP        *http.Client
	Sleep       func(time.Duration) // must return early when the context ends
	Now         func() time.Time
	Log         *log.Logger
	Throttle    *Throttle
	// ThrottleScope separates the throttle memory of different accounts
	// (and of proxy mode) that share one state directory.
	ThrottleScope string

	mu    sync.Mutex
	slots map[string]chan struct{}
}

// Request is one Graph call. Path is relative to BaseURL and starts with "/".
type Request struct {
	Method, Path string
	Query        url.Values
	Body         []byte
	ContentType  string
	// Calendar adds the configured timezone preference.
	Calendar bool
	// Prefer adds further Prefer values (e.g. outlook.body-content-type).
	Prefer []string
	// Headers are extra headers; Authorization and Prefer are the client's.
	Headers http.Header
	// Sink, when set, receives a successful (2xx) body as it streams in,
	// instead of Response.Body. The per-attempt timeout then counts from
	// the last progress (no data for that long ends the attempt), not from
	// the start, and MaxBody (if > 0) is enforced while reading. A GET that
	// already wrote bytes to the sink is not retried.
	Sink    io.Writer
	MaxBody int64
}

// Response is a successful (2xx) answer.
type Response struct {
	Status int
	Header http.Header
	Body   []byte
	// Written is the number of bytes streamed to Request.Sink.
	Written int64
}

// streamError is a failure while streaming a body to a sink.
type streamError struct {
	written int64
	stalled bool
	write   bool
	err     error
}

func (e *streamError) Error() string { return e.err.Error() }
func (e *streamError) Unwrap() error { return e.err }

func (c *Client) t(key string, a ...any) string { return i18n.T(c.Lang, key, a...) }

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// IsLoopback reports whether host is localhost or a loopback IP.
func IsLoopback(host string) bool { return isLoopback(host) }

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// CheckBase applies the credential confinement rule to a base URL that will
// receive a credential: the expected host, or any host with allowCustom; and
// HTTPS, except on loopback. It returns a usage error naming the problem.
func CheckBase(lang, base, expectedHost string, allowCustom bool) *Error {
	u, err := url.Parse(base)
	if err != nil || u.Host == "" {
		return New(KindUsage, i18n.T(lang, "api.bad_base", base))
	}
	if u.User != nil {
		return New(KindUsage, i18n.T(lang, "api.userinfo"))
	}
	host := u.Hostname()
	if !strings.EqualFold(host, expectedHost) && !allowCustom {
		return New(KindUsage, i18n.T(lang, "api.custom_base", host))
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && isLoopback(host)) {
		return New(KindUsage, i18n.T(lang, "api.insecure_base", base))
	}
	return nil
}

// AuthorityHost is the only sign-in host accepted outside tests.
const AuthorityHost = "login.microsoftonline.com"

// CheckAuthority applies the confinement rule to the sign-in host. Unlike a
// Graph base, a custom sign-in host is only accepted on loopback (and with
// allowCustom): a remote one would let someone else serve the login page,
// the device code or the consent link.
func CheckAuthority(lang, host string, allowCustom bool) *Error {
	u, err := url.Parse(host)
	if err != nil || u.Host == "" {
		return New(KindUsage, i18n.T(lang, "api.bad_base", host))
	}
	if !strings.EqualFold(u.Hostname(), AuthorityHost) && !isLoopback(u.Hostname()) {
		return New(KindUsage, i18n.T(lang, "auth.authority_loopback_only"))
	}
	return CheckBase(lang, host, AuthorityHost, allowCustom)
}

// guard rejects a request locally, before anything is sent.
func (c *Client) guard() *Error {
	if c.Proxy {
		if c.BaseURL == "" {
			return New(KindAuth, c.t("api.proxy_no_url"))
		}
		u, err := url.Parse(c.BaseURL)
		if err == nil && u.User != nil {
			return New(KindUsage, c.t("api.userinfo"))
		}
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return New(KindUsage, c.t("api.proxy_bad_url", c.BaseURL))
		}
		return nil
	}
	if err := CheckBase(c.Lang, c.BaseURL, GraphHost, c.AllowCustomBase); err != nil {
		return err
	}
	if c.TokenSource == nil {
		return New(KindAuth, c.t("auth.not_signed_in"))
	}
	return nil
}

// MailboxKey names the mailbox a path addresses, for the concurrency cap and
// the throttle memory: the address under /users/<x>/, else "me".
func MailboxKey(path string) string {
	p, _, _ := strings.Cut(path, "?")
	if rest, ok := strings.CutPrefix(p, "/users/"); ok {
		user, _, _ := strings.Cut(rest, "/")
		if u, err := url.PathUnescape(user); err == nil {
			user = u
		}
		return strings.ToLower(user)
	}
	return "me"
}

func (c *Client) acquire(ctx context.Context, key string) (func(), error) {
	c.mu.Lock()
	if c.slots == nil {
		c.slots = map[string]chan struct{}{}
	}
	ch, ok := c.slots[key]
	if !ok {
		ch = make(chan struct{}, MaxConcurrentPerMailbox)
		c.slots[key] = ch
	}
	c.mu.Unlock()
	select {
	case ch <- struct{}{}:
		return func() { <-ch }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// refuseRedirects never follows a redirect. Go keeps the Authorization header
// across redirects to the same hostname, even from https to http, and a 307/308
// replays a mutation body. Both break promises this client makes.
func refuseRedirects(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }

func (c *Client) prefer(r Request) string {
	vals := []string{`IdType="ImmutableId"`}
	if r.Calendar && c.Timezone != "" {
		vals = append(vals, `outlook.timezone="`+c.Timezone+`"`)
	}
	vals = append(vals, r.Prefer...)
	return strings.Join(vals, ", ")
}

// attempt performs one round trip.
func (c *Client) attempt(ctx context.Context, r Request) (*Response, error) {
	// The token comes first, outside the per-attempt timeout: a refresh has
	// its own bound and may wait for another process's refresh lock, and
	// neither should eat into the request's 30 seconds.
	var tok string
	if !c.Proxy {
		var err error
		tok, err = c.TokenSource(ctx)
		if err != nil {
			var apiErr *Error
			if errors.As(err, &apiErr) {
				return nil, apiErr
			}
			return nil, New(KindAuth, c.t("auth.token_failed", log.Redact(err.Error())))
		}
	}

	timeout := c.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	var cancel context.CancelFunc
	var idle *time.Timer
	var stalled atomic.Bool
	if r.Sink != nil {
		ctx, cancel = context.WithCancel(ctx)
		idle = time.AfterFunc(timeout, func() { stalled.Store(true); cancel() })
		defer idle.Stop()
	} else {
		ctx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	u := strings.TrimRight(c.BaseURL, "/") + r.Path
	if len(r.Query) > 0 {
		sep := "?"
		if strings.Contains(r.Path, "?") {
			sep = "&"
		}
		u += sep + r.Query.Encode()
	}
	var body io.Reader
	if r.Body != nil {
		body = bytes.NewReader(r.Body)
	}
	req, err := http.NewRequestWithContext(ctx, r.Method, u, body)
	if err != nil {
		return nil, New(KindUsage, log.Redact(err.Error()))
	}
	for k, vs := range r.Headers {
		ck := http.CanonicalHeaderKey(k)
		if ck == "Authorization" || ck == "Prefer" {
			continue
		}
		req.Header[ck] = vs
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Prefer", c.prefer(r))
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	if r.ContentType != "" {
		req.Header.Set("Content-Type", r.ContentType)
	}
	if !c.Proxy {
		req.Header.Set("Authorization", "Bearer "+tok)
	}

	httpClient := &http.Client{}
	if c.HTTP != nil {
		cp := *c.HTTP
		httpClient = &cp
	}
	httpClient.CheckRedirect = refuseRedirects
	start := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if r.Sink != nil && resp.StatusCode >= 200 && resp.StatusCode < 300 {
		n, err := c.stream(r, resp.Body, idle, timeout, &stalled)
		c.Log.Request(r.Method, r.Path, resp.StatusCode, time.Since(start))
		if err != nil {
			return nil, err
		}
		return &Response{Status: resp.StatusCode, Header: resp.Header, Written: n}, nil
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	c.Log.Request(r.Method, r.Path, resp.StatusCode, time.Since(start))
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}, nil
}

// stream copies a body to r.Sink, resetting the idle timer on every bit of
// progress and stopping one byte past MaxBody.
func (c *Client) stream(r Request, body io.Reader, idle *time.Timer, timeout time.Duration, stalled *atomic.Bool) (int64, error) {
	src := body
	if r.MaxBody > 0 {
		src = io.LimitReader(body, r.MaxBody+1)
	}
	buf := make([]byte, 64<<10)
	var n int64
	for {
		k, rerr := src.Read(buf)
		if k > 0 {
			idle.Reset(timeout)
			if r.MaxBody > 0 && n+int64(k) > r.MaxBody {
				return n, New(KindRefused, c.t("api.body_too_large", r.Method, log.ShortPath(r.Path), r.MaxBody>>20))
			}
			if _, werr := r.Sink.Write(buf[:k]); werr != nil {
				return n, &streamError{written: n, write: true, err: werr}
			}
			n += int64(k)
		}
		if rerr == io.EOF {
			return n, nil
		}
		if rerr != nil {
			return n, &streamError{written: n, stalled: stalled.Load(), err: rerr}
		}
	}
}

// Do sends a request under the guardrails and the retry policy. The returned
// error is always *Error.
//
//   - 429, and 503 carrying Retry-After, are retried for every method after
//     Retry-After plus jitter, at most MaxAttempts attempts, no single wait
//     longer than MaxWait, all waits within RetryBudget. When that runs out,
//     the end of the throttle is remembered so the next process fails fast.
//   - Network errors and other 5xx are retried for GET only. A write that
//     fails after it may have reached Graph is outcome_unknown, never replayed.
func (c *Client) Do(ctx context.Context, r Request) (*Response, error) {
	if err := c.guard(); err != nil {
		return nil, err
	}
	path := log.ShortPath(r.Path)
	mailbox := MailboxKey(r.Path)
	key := c.ThrottleScope + "|" + mailbox
	if until := c.Throttle.Until(key); !until.IsZero() {
		return nil, New(KindRateLimited, c.t("api.throttled_until", r.Method, path, until.Local().Format(time.RFC3339)))
	}
	release, err := c.acquire(ctx, mailbox)
	if err != nil {
		return nil, New(KindTransport, c.t("api.interrupted", r.Method, path))
	}
	defer release()

	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	budget := c.RetryBudget
	if budget == 0 {
		budget = 90 * time.Second
	}
	maxWait := c.MaxWait
	if maxWait == 0 {
		maxWait = 60 * time.Second
	}
	maxAttempts := c.MaxAttempts
	if maxAttempts == 0 {
		maxAttempts = 3
	}
	read := r.Method == http.MethodGet

	var waited time.Duration
	backoff := time.Second
	for attempt := 1; ; attempt++ {
		// Writes are only retried after an answer that proves they were not
		// applied, so an interruption here never leaves a write half-done.
		if ctx.Err() != nil {
			return nil, New(KindTransport, c.t("api.interrupted", r.Method, path))
		}
		resp, err := c.attempt(ctx, r)
		if err != nil {
			var apiErr *Error
			if errors.As(err, &apiErr) {
				return nil, apiErr
			}
			var se *streamError
			if errors.As(err, &se) {
				switch {
				case se.write:
					return nil, New(KindUsage, c.t("api.sink_failed", log.Redact(se.err.Error())))
				case se.stalled:
					return nil, New(KindTransport, c.t("api.download_stalled", r.Method, path, se.written))
				case se.written > 0:
					// Retrying would fetch everything again; leave that
					// decision to the caller.
					return nil, New(KindTransport, c.t("api.download_interrupted", r.Method, path, se.written, transportMessage(se.err)))
				}
			}
			msg := transportMessage(err)
			if read || presend(err) {
				if attempt < maxAttempts && ctx.Err() == nil {
					sleep(backoff)
					backoff *= 2
					continue
				}
				return nil, New(KindTransport, c.t("api.transport", r.Method, path, msg))
			}
			return nil, New(KindOutcomeUnknown, c.t("api.outcome_unknown", r.Method, path, msg))
		}
		st := resp.Status
		switch {
		case st >= 200 && st < 300:
			return resp, nil
		case st >= 300 && st < 400:
			return nil, &Error{Kind: KindValidation, Status: st, Details: details(resp),
				Message: c.t("api.redirect", r.Method, path, st, location(resp.Header.Get("Location")))}
		case st == 429 || (st == 503 && (hasRetryAfter(resp) || read)):
			wait := retryAfter(resp.Header, c.now(), backoff)
			if wait > maxWait || attempt >= maxAttempts || waited+wait > budget {
				until := c.now().Add(wait)
				if hasRetryAfter(resp) {
					c.Throttle.Remember(key, until)
				}
				// 429, and 503 with Retry-After, mean "not applied, wait".
				if st == 429 || hasRetryAfter(resp) {
					return nil, &Error{Kind: KindRateLimited, Status: st, Details: details(resp),
						Message: c.t("api.rate_limited", r.Method, path, until.Local().Format(time.RFC3339))}
				}
				return nil, c.statusError(r, resp)
			}
			wait += jitter()
			waited += wait
			c.Log.Printf("%s %s: HTTP %d, waiting %s", r.Method, path, st, wait.Round(time.Millisecond))
			sleep(wait)
			backoff *= 2
			continue
		case st >= 500 && read && attempt < maxAttempts:
			sleep(backoff)
			backoff *= 2
			continue
		case st >= 500 && !read:
			// Any other 5xx on a write (including 503 without Retry-After)
			// does not prove the write was not applied.
			return nil, &Error{Kind: KindOutcomeUnknown, Status: st, Details: details(resp),
				Message: c.t("api.outcome_unknown", r.Method, path, "HTTP "+strconv.Itoa(st))}
		}
		return nil, c.statusError(r, resp)
	}
}

// graphError is the error envelope Graph returns.
type graphError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func graphCode(resp *Response) string {
	var g graphError
	if json.Unmarshal(resp.Body, &g) == nil {
		return g.Error.Code
	}
	return ""
}

func details(resp *Response) any {
	if len(resp.Body) == 0 {
		return nil
	}
	var v any
	if json.Unmarshal(resp.Body, &v) == nil {
		return redactValue(v)
	}
	s := string(resp.Body)
	if len(s) > 500 {
		s = s[:500]
	}
	return log.Redact(s)
}

// statusError maps a non-2xx answer to the error contract.
func (c *Client) statusError(r Request, resp *Response) *Error {
	st := resp.Status
	path := log.ShortPath(r.Path)
	code := graphCode(resp)
	e := &Error{Status: st, Details: details(resp)}
	switch {
	case st == 401:
		e.Kind = KindAuth
		if c.Proxy {
			e.Message = c.t("api.unauthorized_proxy", r.Method, path)
		} else {
			e.Message = c.t("api.unauthorized", r.Method, path)
		}
	case st == 403 && code == "ErrorGroupIsUsedInNonGroupURI":
		e.Kind = KindForbidden
		e.Message = c.t("api.group_mailbox", r.Method, path)
	case st == 403:
		e.Kind = KindForbidden
		e.Message = c.t("api.forbidden", r.Method, path)
	case (st == 404 || st == 410) && code == "ErrorItemNotFound" && MailboxKey(r.Path) != "me":
		e.Kind = KindNotFound
		e.Message = c.t("api.mailbox_no_access", r.Method, path)
	case st == 404 || st == 410:
		e.Kind = KindNotFound
		e.Message = c.t("api.not_found", r.Method, path, st)
	case st == 409:
		e.Kind = KindConflict
		e.Message = c.t("api.exists", r.Method, path)
		if graphCode(resp) == "ErrorFolderExists" {
			e.Message = c.t("api.folder_exists", r.Method, path)
		}
	case st == 412:
		e.Kind = KindConflict
		e.Message = c.t("api.conflict", r.Method, path)
	case st >= 500:
		e.Kind = KindServer
		e.Message = c.t("api.server", r.Method, path, st)
	default:
		e.Kind = KindValidation
		e.Message = c.t("api.validation", r.Method, path, st)
	}
	if code != "" {
		e.Message += " [" + code + "]"
	}
	return e
}

func hasRetryAfter(resp *Response) bool { return resp.Header.Get("Retry-After") != "" }

// redactValue applies log.Redact to every string in a parsed JSON value, so
// error details get the same treatment as plain-text bodies.
func redactValue(v any) any {
	switch x := v.(type) {
	case string:
		return log.Redact(x)
	case []any:
		for i := range x {
			x[i] = redactValue(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = redactValue(x[k])
		}
	}
	return v
}

// location shows a redirect target without query, fragment or userinfo.
func location(loc string) string {
	u, err := url.Parse(loc)
	if err != nil {
		return "?"
	}
	u.RawQuery, u.Fragment, u.User = "", "", nil
	return log.Redact(u.String())
}

// transportMessage describes a network error without the request URL, which
// can carry a query (search words) or an address.
func transportMessage(err error) string {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return log.Redact(err.Error())
}
