package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/i18n"
)

// uploadHostSuffixes are the hosts Graph hands out upload sessions on.
var uploadHostSuffixes = []string{".office365.com", ".office.com", ".outlook.com"}

// CheckUploadURL accepts the pre-authenticated URL of an upload session only
// on HTTPS and a Microsoft mail host. With allowLoopback (the test opt-in,
// M365_ALLOW_CUSTOM_BASE=1) a loopback address is accepted too.
func CheckUploadURL(lang, raw string, allowLoopback bool) *Error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return New(KindValidation, i18n.T(lang, "api.upload_url_refused", "?"))
	}
	host := strings.ToLower(u.Hostname())
	if allowLoopback && isLoopback(host) && (u.Scheme == "http" || u.Scheme == "https") {
		return nil
	}
	if u.Scheme != "https" {
		return New(KindValidation, i18n.T(lang, "api.upload_url_refused", host))
	}
	for _, s := range uploadHostSuffixes {
		if strings.HasSuffix(host, s) || host == strings.TrimPrefix(s, ".") {
			return nil
		}
	}
	return New(KindValidation, i18n.T(lang, "api.upload_url_refused", host))
}

// PutChunk sends one chunk of an attachment upload session. The upload URL
// is pre-authenticated and lives on another host, so the request never
// carries Authorization (nor Prefer), redirects are refused and the URL,
// which holds a credential in its query, is never logged or reported.
// The caller has checked the URL with CheckUploadURL.
func (c *Client) PutChunk(ctx context.Context, uploadURL string, chunk []byte, start, total int64) (*Response, error) {
	u, err := url.Parse(uploadURL)
	if err != nil {
		return nil, New(KindValidation, c.t("api.upload_url_refused", "?"))
	}
	maxWait := c.MaxWait
	if maxWait == 0 {
		maxWait = 60 * time.Second
	}
	sleep := c.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	// A PUT of the same range is idempotent, so a throttled chunk is sent
	// once more after Retry-After (bounded by MaxWait).
	for attempt := 1; ; attempt++ {
		r, err := c.putChunkOnce(ctx, u, uploadURL, chunk, start, total)
		var apiErr *Error
		if attempt == 1 && errors.As(err, &apiErr) && apiErr.Status == 429 && r != nil {
			wait := retryAfter(r.Header, c.now(), time.Second)
			if wait <= maxWait && ctx.Err() == nil {
				wait += jitter()
				c.Log.Printf("PUT %s: HTTP 429, waiting %s", u.Hostname(), wait.Round(time.Millisecond))
				sleep(wait)
				continue
			}
		}
		return r, err
	}
}

// putChunkOnce sends one PUT. On an error answer it returns the response
// too, so the caller can read Retry-After.
func (c *Client) putChunkOnce(ctx context.Context, u *url.URL, uploadURL string, chunk []byte, start, total int64) (*Response, error) {
	what := "PUT " + u.Hostname()
	timeout := c.Timeout
	if timeout == 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, bytes.NewReader(chunk))
	if err != nil {
		return nil, New(KindValidation, c.t("api.upload_url_refused", u.Hostname()))
	}
	req.ContentLength = int64(len(chunk))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, start+int64(len(chunk))-1, total))
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	httpClient := &http.Client{}
	if c.HTTP != nil {
		cp := *c.HTTP
		httpClient = &cp
	}
	httpClient.CheckRedirect = refuseRedirects
	begin := time.Now()
	resp, err := httpClient.Do(req)
	if err != nil {
		if presend(err) {
			return nil, New(KindTransport, c.t("api.transport", "PUT", u.Hostname(), transportMessage(err)))
		}
		return nil, New(KindOutcomeUnknown, c.t("api.outcome_unknown", "PUT", u.Hostname(), transportMessage(err)))
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	c.Log.Printf("%s -> %d (%s)", what, resp.StatusCode, time.Since(begin).Round(time.Millisecond))
	r := &Response{Status: resp.StatusCode, Header: resp.Header, Body: raw}
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return r, nil
	case resp.StatusCode >= 300 && resp.StatusCode < 400:
		return r, &Error{Kind: KindValidation, Status: resp.StatusCode, Details: details(r),
			Message: c.t("api.redirect", "PUT", u.Hostname(), resp.StatusCode, location(resp.Header.Get("Location")))}
	case resp.StatusCode == 429 || resp.StatusCode == 503:
		return r, &Error{Kind: KindRateLimited, Status: resp.StatusCode, Details: details(r),
			Message: c.t("api.upload_throttled", u.Hostname())}
	}
	return r, c.statusError(Request{Method: http.MethodPut, Path: "/" + u.Hostname()}, r)
}
