package refs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestParse(t *testing.T) {
	cases := map[string]struct {
		name, kind string
		n          int
		ok         bool
	}{
		"work/12":   {"work", "", 12, true},
		"office/3":  {"office", "", 3, true},
		"work/e3":   {"work", "e", 3, true},
		"office/e1": {"office", "e", 1, true},
		"work/0":    {"", "", 0, false},
		"work/e0":   {"", "", 0, false},
		"work/x":    {"", "", 0, false},
		"work/x3":   {"", "", 0, false},
		"AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0AqJ4LcDj6VUe0dVoYHBhqPwAAAw7wkgAA": {"", "", 0, false},
		"a/b/1": {"", "", 0, false},
	}
	for in, want := range cases {
		name, kind, n, ok := Parse(in)
		if name != want.name || kind != want.kind || n != want.n || ok != want.ok {
			t.Errorf("Parse(%q) = %q %q %d %v", in, name, kind, n, ok)
		}
	}
}

var (
	work   = Namespace{Account: "work"}
	office = Namespace{Account: "work", Mailbox: "office"}
)

func TestAssignResolve(t *testing.T) {
	x := &Index{Dir: t.TempDir()}
	ctx := context.Background()
	got, err := x.Assign(ctx, work, []string{"id-a", "id-b"})
	if err != nil || got[0] != "work/1" || got[1] != "work/2" {
		t.Fatalf("assign %v %v", got, err)
	}
	got, _ = x.Assign(ctx, work, []string{"id-b", "id-c"})
	if got[0] != "work/2" || got[1] != "work/3" {
		t.Fatalf("an id keeps its number: %v", got)
	}
	got, _ = x.Assign(ctx, office, []string{"id-a"})
	if got[0] != "office/1" {
		t.Fatalf("indexes are per name: %v", got)
	}
	ns, id, err := x.Resolve("work/3", "work")
	if err != nil || ns != work || id != "id-c" {
		t.Fatalf("resolve %v %q %v", ns, id, err)
	}
	ns, id, err = x.Resolve("office/1", "work")
	if err != nil || ns != office || id != "id-a" {
		t.Fatalf("mailbox ref %v %q %v", ns, id, err)
	}
	if _, _, err := x.Resolve("work/99", "work"); !errors.Is(err, ErrUnknownRef) {
		t.Fatalf("unknown ref: %v", err)
	}
	full := "AAkALgAAAAAAHYQDEapmEc2byACqAC-EWg0AqJ4LcDj6VUe0dVoYHBhqPwAAAw7wkgAA"
	if ns, id, err := x.Resolve(full, "work"); err != nil || ns != (Namespace{}) || id != full {
		t.Fatal("full ids pass through")
	}
	if _, err := x.Assign(ctx, Namespace{Account: "a/b"}, []string{"x"}); err == nil {
		t.Fatal("invalid name")
	}
}

func TestBounded(t *testing.T) {
	x := &Index{Dir: t.TempDir()}
	ids := make([]string, MaxEntries+10)
	for i := range ids {
		ids[i] = fmt.Sprintf("id-%d", i)
	}
	x.Assign(context.Background(), work, ids)
	if _, _, err := x.Resolve("work/1", "work"); !errors.Is(err, ErrUnknownRef) {
		t.Fatal("oldest refs are forgotten")
	}
	if _, id, err := x.Resolve(fmt.Sprintf("work/%d", MaxEntries+10), "work"); err != nil || id != ids[len(ids)-1] {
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
				got, err := x.Assign(context.Background(), work, []string{id})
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

// Accounts and mailbox aliases have separate files: a mailbox alias named
// like another account never touches that account's refs.
func TestNamespacesSeparateFiles(t *testing.T) {
	dir := t.TempDir()
	x := &Index{Dir: dir}
	ctx := context.Background()
	x.Assign(ctx, Namespace{Account: "private"}, []string{"id-private"})
	x.Assign(ctx, Namespace{Account: "work", Mailbox: "private"}, []string{"id-shared"})
	if _, id, _ := x.Resolve("private/1", "private"); id != "id-private" {
		t.Fatalf("account ref %q", id)
	}
	if _, id, _ := x.Resolve("private/1", "work"); id != "id-shared" {
		t.Fatalf("mailbox ref %q", id)
	}
	for _, f := range []string{"private.json", "work~private.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
}

// Events are numbered apart from messages, in their own files, and their
// refs carry the kind.
func TestEventRefs(t *testing.T) {
	dir := t.TempDir()
	x := &Index{Dir: dir}
	ctx := context.Background()
	x.Assign(ctx, work, []string{"msg-a"})
	got, err := x.Assign(ctx, Namespace{Account: "work", Kind: KindEvent}, []string{"ev-a", "ev-b"})
	if err != nil || got[0] != "work/e1" || got[1] != "work/e2" {
		t.Fatalf("%v %v", got, err)
	}
	got, _ = x.Assign(ctx, Namespace{Account: "work", Mailbox: "office", Kind: KindEvent}, []string{"ev-c"})
	if got[0] != "office/e1" {
		t.Fatalf("%v", got)
	}
	ns, id, err := x.Resolve("work/e2", "work")
	if err != nil || id != "ev-b" || ns != (Namespace{Account: "work", Kind: KindEvent}) {
		t.Fatalf("%v %q %v", ns, id, err)
	}
	if _, id, _ := x.Resolve("work/1", "work"); id != "msg-a" {
		t.Fatalf("message ref %q", id)
	}
	if ns, id, _ := x.Resolve("office/e1", "work"); id != "ev-c" || ns.Mailbox != "office" || ns.Kind != KindEvent {
		t.Fatalf("%v %q", ns, id)
	}
	for _, f := range []string{"work.json", "work+events.json", "work~office+events.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("%s: %v", f, err)
		}
	}
	if _, err := x.Assign(ctx, Namespace{Account: "work", Kind: "x"}, []string{"id"}); err == nil {
		t.Fatal("unknown kind")
	}
}

func TestInMemoryIndex(t *testing.T) {
	x := &Index{}
	got, err := x.Assign(context.Background(), work, []string{"a", "b"})
	if err != nil || got[1] != "work/2" {
		t.Fatalf("%v %v", got, err)
	}
	if _, id, err := x.Resolve("work/2", "work"); err != nil || id != "b" {
		t.Fatalf("%q %v", id, err)
	}
	if _, _, err := (&Index{}).Resolve("work/2", "work"); !errors.Is(err, ErrUnknownRef) {
		t.Fatal("memory is per index")
	}
}

func TestLookupDoesNotAssign(t *testing.T) {
	x := &Index{Dir: t.TempDir()}
	ns := Namespace{Account: "work"}
	if _, err := x.Assign(context.Background(), ns, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	got, err := x.Lookup(ns, []string{"b", "c"})
	if err != nil || len(got) != 1 || got["b"] != "work/2" {
		t.Fatalf("%v %v", got, err)
	}
	if _, _, err := x.Resolve("work/3", "work"); err != ErrUnknownRef {
		t.Fatal("lookup assigned")
	}
}
