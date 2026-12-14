package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
)

type batchReq struct {
	Requests []struct {
		ID      string            `json:"id"`
		Method  string            `json:"method"`
		URL     string            `json:"url"`
		Body    json.RawMessage   `json:"body"`
		Headers map[string]string `json:"headers"`
	} `json:"requests"`
}

// 45 items make 3 requests of at most 20; an item answered 429 is sent again
// and succeeds; a 404 item fails with kind not_found; the rest succeed.
func TestBatchSplitsAndRetries(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	var sizes []int
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1.0/$batch" {
			t.Errorf("%s %s", r.Method, r.URL.Path)
		}
		var in batchReq
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		sizes = append(sizes, len(in.Requests))
		var out []map[string]any
		for _, q := range in.Requests {
			seen[q.ID]++
			if q.Headers["Prefer"] != `IdType="ImmutableId"` || !strings.HasPrefix(q.URL, "/me/messages/") {
				t.Errorf("item %+v", q)
			}
			switch {
			case q.ID == "7" && seen[q.ID] == 1:
				out = append(out, map[string]any{"id": q.ID, "status": 429, "headers": map[string]string{"Retry-After": "2"},
					"body": map[string]any{"error": map[string]string{"code": "TooManyRequests"}}})
			case q.ID == "30":
				out = append(out, map[string]any{"id": q.ID, "status": 404,
					"body": map[string]any{"error": map[string]string{"code": "ErrorItemNotFound", "message": "invented"}}})
			default:
				out = append(out, map[string]any{"id": q.ID, "status": 201, "body": map[string]string{"id": "new-" + q.ID}})
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"responses": out})
	})
	c, sl := client(t, f)
	var items []BatchItem
	for i := 0; i < 45; i++ {
		items = append(items, BatchItem{ID: fmt.Sprint(i), Method: "POST", URL: fmt.Sprintf("/me/messages/m%d/move", i),
			Body: map[string]string{"destinationId": "archive"}})
	}
	res, err := c.Batch(context.Background(), items)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 45 {
		t.Fatalf("%d results", len(res))
	}
	if f.count() != 4 || sizes[0] != 20 || sizes[1] != 20 || sizes[2] != 5 || sizes[3] != 1 {
		t.Fatalf("requests %d, sizes %v", f.count(), sizes)
	}
	if seen["7"] != 2 || len(sl.waits) != 1 || sl.waits[0] < 2e9 {
		t.Fatalf("retry: seen %d waits %v", seen["7"], sl.waits)
	}
	for i, r := range res {
		if r.ID != fmt.Sprint(i) {
			t.Fatalf("order: %d is %s", i, r.ID)
		}
		switch {
		case i == 30:
			if r.Err == nil || r.Err.Kind != KindNotFound || r.Status != 404 {
				t.Fatalf("%+v", r)
			}
		case r.Err != nil || r.Status != 201 || !strings.Contains(string(r.Body), "new-"+r.ID):
			t.Fatalf("%d: %+v %v", i, r, r.Err)
		}
	}
}

// A whole batch request that fails marks its items and every later item
// with that error; nothing after it is sent.
func TestBatchOuterFailureStops(t *testing.T) {
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) { graphErr(w, 403, "ErrorAccessDenied") })
	c, _ := client(t, f)
	items := make([]BatchItem, 25)
	for i := range items {
		items[i] = BatchItem{ID: fmt.Sprint(i), Method: "PATCH", URL: "/me/messages/x", Body: map[string]bool{"isRead": true}}
	}
	res, err := c.Batch(context.Background(), items)
	if err != nil {
		t.Fatal(err)
	}
	if f.count() != 1 || len(res) != 25 {
		t.Fatalf("%d %d", f.count(), len(res))
	}
	for _, r := range res {
		if r.Err == nil || r.Err.Kind != KindForbidden {
			t.Fatalf("%+v", r)
		}
	}
}

// Exchange answers parallel PATCHes in one batch with 412
// ErrorIrresolvableConflict (measured in the test tenant). A PATCH without
// If-Match sets absolute values, so it is sent again; one with If-Match, or
// another 412, is a conflict.
func TestBatchRetriesIrresolvableConflict(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	f := newFake(t, func(n int, w http.ResponseWriter, r *http.Request) {
		var in batchReq
		json.NewDecoder(r.Body).Decode(&in)
		mu.Lock()
		var out []map[string]any
		for _, q := range in.Requests {
			seen[q.ID]++
			conflict := map[string]any{"id": q.ID, "status": 412,
				"body": map[string]any{"error": map[string]string{"code": "ErrorIrresolvableConflict", "message": "invented"}}}
			switch {
			case q.ID == "a" && seen[q.ID] == 1, q.ID == "b":
				out = append(out, conflict)
			case q.ID == "c":
				conflict["body"] = map[string]any{"error": map[string]string{"code": "ErrorPreconditionFailed"}}
				out = append(out, conflict)
			default:
				out = append(out, map[string]any{"id": q.ID, "status": 200, "body": map[string]string{"id": q.ID}})
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"responses": out})
	})
	c, _ := client(t, f)
	flag := map[string]any{"flag": map[string]string{"flagStatus": "flagged"}}
	res, err := c.Batch(context.Background(), []BatchItem{
		{ID: "a", Method: "PATCH", URL: "/me/messages/a", Body: flag},
		{ID: "b", Method: "PATCH", URL: "/me/messages/b", Body: flag, Headers: map[string]string{"If-Match": "x"}},
		{ID: "c", Method: "PATCH", URL: "/me/messages/c", Body: flag},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res[0].Err != nil || seen["a"] != 2 {
		t.Fatalf("a: %+v seen %d", res[0], seen["a"])
	}
	if res[1].Err == nil || res[1].Err.Kind != KindConflict || seen["b"] != 1 {
		t.Fatalf("b: %+v seen %d", res[1], seen["b"])
	}
	if res[2].Err == nil || res[2].Err.Kind != KindConflict || seen["c"] != 1 {
		t.Fatalf("c: %+v seen %d", res[2], seen["c"])
	}
}
