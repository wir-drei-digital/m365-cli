package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// BatchSize is the most requests Graph accepts in one $batch.
const BatchSize = 20

// BatchItem is one request inside a JSON batch. URL is relative to the
// version root, e.g. /me/messages/{id}/move. Body is marshalled as JSON.
type BatchItem struct {
	ID      string
	Method  string
	URL     string
	Body    any
	Headers map[string]string
}

// BatchResult is the answer to one item, in the order of the items. Err is
// set when the item failed, with the same kinds a single request gets.
type BatchResult struct {
	ID     string
	Status int
	Body   []byte
	Err    *Error
}

type batchRequestItem struct {
	ID      string            `json:"id"`
	Method  string            `json:"method"`
	URL     string            `json:"url"`
	Body    any               `json:"body,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

type batchResponseItem struct {
	ID      string            `json:"id"`
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

// Batch sends items through Graph JSON batching, BatchSize per request.
// Every item asks for immutable ids. Items answered 429, or 503 with
// Retry-After (any 5xx for GET), are sent again in a later round within the
// client's retry budget and attempt limit. A failing batch request (not an
// item) marks its items and all later ones with its error and sends
// nothing more: after an auth, throttling or transport failure the next
// request would fail the same way, and an outcome_unknown must not be
// repeated. The returned error is reserved for invalid input.
func (c *Client) Batch(ctx context.Context, items []BatchItem) ([]BatchResult, error) {
	res := make([]BatchResult, len(items))
	for i, it := range items {
		res[i].ID = it.ID
	}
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

	pending := make([]int, len(items))
	for i := range items {
		pending[i] = i
	}
	var waited time.Duration
	backoff := time.Second
	for attempt := 1; len(pending) > 0; attempt++ {
		var again []int
		var wait time.Duration
		for start := 0; start < len(pending); start += BatchSize {
			end := min(start+BatchSize, len(pending))
			chunk := pending[start:end]
			answers, err := c.sendBatch(ctx, items, chunk)
			if err != nil {
				for _, i := range pending[start:] {
					res[i].Err = err
				}
				for _, i := range again {
					res[i].Err = err
				}
				return res, nil
			}
			for _, i := range chunk {
				a, ok := answers[items[i].ID]
				if !ok {
					res[i].Err = New(KindOutcomeUnknown, c.t("api.batch_missing", items[i].Method, items[i].URL))
					continue
				}
				res[i].Status, res[i].Body, res[i].Err = a.Status, a.Body, nil
				h := http.Header{}
				for k, v := range a.Headers {
					h.Set(k, v)
				}
				read := items[i].Method == http.MethodGet
				retry := a.Status == 429 || (a.Status == 503 && (h.Get("Retry-After") != "" || read)) ||
					(a.Status >= 500 && read) || irresolvable(items[i], a)
				if retry && attempt < maxAttempts {
					again = append(again, i)
					wait = max(wait, retryAfter(h, c.now(), backoff))
					continue
				}
				res[i].Err = c.itemError(items[i], a.Status, h, a.Body)
			}
		}
		if len(again) == 0 {
			break
		}
		if wait > maxWait || waited+wait > budget {
			for _, i := range again {
				res[i].Err = c.itemError(items[i], res[i].Status, http.Header{"Retry-After": {strconv.Itoa(int(wait.Seconds()))}}, res[i].Body)
			}
			break
		}
		wait += jitter()
		waited += wait
		c.Log.Printf("POST /$batch: %d items throttled, waiting %s", len(again), wait.Round(time.Millisecond))
		sleep(wait)
		if ctx.Err() != nil {
			for _, i := range again {
				res[i].Err = New(KindTransport, c.t("api.interrupted", items[i].Method, items[i].URL))
			}
			break
		}
		backoff *= 2
		pending = again
	}
	return res, nil
}

// sendBatch posts the items at idx as one $batch and returns the answers by
// id.
func (c *Client) sendBatch(ctx context.Context, items []BatchItem, idx []int) (map[string]batchResponseItem, *Error) {
	reqs := make([]batchRequestItem, 0, len(idx))
	for _, i := range idx {
		it := items[i]
		h := map[string]string{"Prefer": `IdType="ImmutableId"`}
		for k, v := range it.Headers {
			h[k] = v
		}
		if it.Body != nil {
			h["Content-Type"] = "application/json"
		}
		reqs = append(reqs, batchRequestItem{ID: it.ID, Method: it.Method, URL: it.URL, Body: it.Body, Headers: h})
	}
	raw, err := json.Marshal(map[string]any{"requests": reqs})
	if err != nil {
		return nil, New(KindUsage, err.Error())
	}
	resp, err := c.Do(ctx, Request{Method: http.MethodPost, Path: "/$batch", Body: raw, ContentType: "application/json"})
	if err != nil {
		if e, ok := err.(*Error); ok {
			return nil, e
		}
		return nil, New(KindTransport, err.Error())
	}
	var out struct {
		Responses []batchResponseItem `json:"responses"`
	}
	if json.Unmarshal(resp.Body, &out) != nil {
		// The items may have been applied; the answer cannot say which.
		return nil, New(KindOutcomeUnknown, c.t("api.bad_json", "POST /$batch"))
	}
	answers := make(map[string]batchResponseItem, len(out.Responses))
	for _, a := range out.Responses {
		answers[a.ID] = a
	}
	return answers, nil
}

// itemError maps one item's answer to the error contract, like Do does for
// a single request; nil for 2xx.
func (c *Client) itemError(it BatchItem, st int, h http.Header, body []byte) *Error {
	resp := &Response{Status: st, Header: h, Body: body}
	r := Request{Method: it.Method, Path: it.URL}
	read := it.Method == http.MethodGet
	switch {
	case st >= 200 && st < 300:
		return nil
	case st >= 300 && st < 400:
		return &Error{Kind: KindValidation, Status: st, Details: details(resp),
			Message: c.t("api.redirect", it.Method, it.URL, st, location(h.Get("Location")))}
	case st == 429 || (st == 503 && h.Get("Retry-After") != ""):
		until := c.now().Add(retryAfter(h, c.now(), time.Second))
		return &Error{Kind: KindRateLimited, Status: st, Details: details(resp),
			Message: c.t("api.rate_limited", it.Method, it.URL, until.Local().Format(time.RFC3339))}
	case st >= 500 && !read:
		return &Error{Kind: KindOutcomeUnknown, Status: st, Details: details(resp),
			Message: c.t("api.outcome_unknown", it.Method, it.URL, "HTTP "+strconv.Itoa(st))}
	}
	return c.statusError(r, resp)
}

// irresolvable reports Exchange's 412 ErrorIrresolvableConflict on a PATCH
// without If-Match: parallel changes in one batch collide (measured), and
// such a PATCH sets absolute values, so sending it again is safe.
func irresolvable(it BatchItem, a batchResponseItem) bool {
	if a.Status != http.StatusPreconditionFailed || it.Method != http.MethodPatch {
		return false
	}
	for k := range it.Headers {
		if strings.EqualFold(k, "If-Match") {
			return false
		}
	}
	var g graphError
	return json.Unmarshal(a.Body, &g) == nil && g.Error.Code == "ErrorIrresolvableConflict"
}
