package refs

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
)

func TestParse(t *testing.T) {
	cases := map[string]struct {
		name string
		n    int
		ok   bool
	}{
		"work/12":  {"work", 12, true},
		"office/3": {"office", 3, true},
		"work/0":   {"", 0, false},
		"work/x":   {"", 0, false},
		"AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0AqJ4LcDj6VUe0dVoYHBhqPwAAAw7wkgAA": {"", 0, false},
		"a/b/1": {"", 0, false},
	}
	for in, want := range cases {
		name, n, ok := Parse(in)
		if name != want.name || n != want.n || ok != want.ok {
			t.Errorf("Parse(%q) = %q %d %v", in, name, n, ok)
		}
	}
}

func TestAssignResolve(t *testing.T) {
	x := &Index{Dir: t.TempDir()}
	ctx := context.Background()
	got, err := x.Assign(ctx, "work", []string{"id-a", "id-b"})
	if err != nil || got[0] != "work/1" || got[1] != "work/2" {
		t.Fatalf("assign %v %v", got, err)
	}
	got, _ = x.Assign(ctx, "work", []string{"id-b", "id-c"})
	if got[0] != "work/2" || got[1] != "work/3" {
		t.Fatalf("an id keeps its number: %v", got)
	}
	got, _ = x.Assign(ctx, "office", []string{"id-a"})
	if got[0] != "office/1" {
		t.Fatalf("indexes are per name: %v", got)
	}
	name, id, err := x.Resolve("work/3")
	if err != nil || name != "work" || id != "id-c" {
		t.Fatalf("resolve %q %q %v", name, id, err)
	}
	if _, _, err := x.Resolve("work/99"); !errors.Is(err, ErrUnknownRef) {
		t.Fatalf("unknown ref: %v", err)
	}
	full := "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0AqJ4LcDj6VUe0dVoYHBhqPwAAAw7wkgAA"
	if name, id, err := x.Resolve(full); err != nil || name != "" || id != full {
		t.Fatal("full ids pass through")
	}
	if _, err := x.Assign(ctx, "a/b", []string{"x"}); err == nil {
		t.Fatal("invalid name")
	}
}

func TestBounded(t *testing.T) {
	x := &Index{Dir: t.TempDir()}
	ids := make([]string, MaxEntries+10)
	for i := range ids {
		ids[i] = fmt.Sprintf("id-%d", i)
	}
	x.Assign(context.Background(), "work", ids)
	if _, _, err := x.Resolve("work/1"); !errors.Is(err, ErrUnknownRef) {
		t.Fatal("oldest refs are forgotten")
	}
	if _, id, err := x.Resolve(fmt.Sprintf("work/%d", MaxEntries+10)); err != nil || id != ids[len(ids)-1] {
		t.Fatal("newest refs stay")
	}
}

// Parallel writers never hand out one number twice.
func TestConcurrentAssign(t *testing.T) {
	x := &Index{Dir: t.TempDir()}
	var wg sync.WaitGroup
	var mu sync.Mutex
	seen := map[string]string{}
	for w := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 5 {
				id := fmt.Sprintf("w%d-%d", w, i)
				got, err := x.Assign(context.Background(), "work", []string{id})
				if err != nil {
					t.Error(err)
					return
				}
				mu.Lock()
				if prev, dup := seen[got[0]]; dup && prev != id {
					t.Errorf("%s given to %s and %s", got[0], prev, id)
				}
				seen[got[0]] = id
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(seen) != 30 {
		t.Fatalf("%d refs for 30 ids", len(seen))
	}
}
