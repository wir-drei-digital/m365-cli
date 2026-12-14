// Package refs maps short refs such as "work/12" to immutable Graph ids.
//
// Listings show messages as <account|mailbox>/<n> and events as
// <account|mailbox>/e<n>. A small index per account or mailbox, and per kind,
// in the state directory remembers which id each number stands for. Full ids
// are accepted wherever a ref is.
package refs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/lockfile"
)

// MaxEntries bounds an index; the oldest numbers are forgotten first.
const MaxEntries = 2000

// ErrUnknownRef means a ref looked like <name>/<n> but is not in the index.
var ErrUnknownRef = errors.New("unknown ref")

// Kinds of refs. Messages have no prefix (work/12), events carry an "e"
// (work/e3), so a message ref can never be taken for an event or the other
// way round.
const (
	KindMessage = ""
	KindEvent   = "e"
)

var refRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{0,63})/(e?)([1-9][0-9]{0,8})$`)

// Parse splits a ref into name, kind and number. ok is false for anything
// that is not a ref (for example a full id).
func Parse(s string) (name, kind string, n int, ok bool) {
	m := refRe.FindStringSubmatch(s)
	if m == nil {
		return "", "", 0, false
	}
	n, err := strconv.Atoi(m[3])
	if err != nil {
		return "", "", 0, false
	}
	return m[1], m[2], n, true
}

// Format builds a ref.
func Format(name, kind string, n int) string { return name + "/" + kind + strconv.Itoa(n) }

// Namespace is the account, or a shared mailbox of an account, that a ref
// belongs to, and the kind of item. Accounts and mailbox aliases live in
// separate index files (<account>.json and <account>~<mailbox>.json), so an
// alias can never read or overwrite an account's refs; events have their own
// files (<account>+events.json), since "+" cannot appear in a name.
type Namespace struct {
	Account, Mailbox, Kind string
}

// Name is how refs of this namespace are shown: the mailbox alias, else the
// account name.
func (n Namespace) Name() string {
	if n.Mailbox != "" {
		return n.Mailbox
	}
	return n.Account
}

func (n Namespace) file() string {
	f := n.Account
	if n.Mailbox != "" {
		f += "~" + n.Mailbox
	}
	if n.Kind == KindEvent {
		f += "+events"
	}
	return f
}

func (n Namespace) valid() bool {
	return config.ValidName(n.Account) && (n.Mailbox == "" || config.ValidName(n.Mailbox)) &&
		(n.Kind == KindMessage || n.Kind == KindEvent)
}

// Index stores the refs below Dir. With Dir "" (proxy mode without a config
// location) the index lives in memory for the process only.
type Index struct {
	Dir string

	mu  sync.Mutex
	mem map[string]*file
}

type file struct {
	Next int               `json:"next"`
	IDs  map[string]string `json:"ids"`
}

func (x *Index) path(name string) string { return filepath.Join(x.Dir, name+".json") }

func (x *Index) load(name string) (*file, error) {
	f := &file{Next: 1, IDs: map[string]string{}}
	if x.Dir == "" {
		if m := x.mem[name]; m != nil {
			cp := &file{Next: m.Next, IDs: map[string]string{}}
			for k, v := range m.IDs {
				cp.IDs[k] = v
			}
			return cp, nil
		}
		return f, nil
	}
	raw, err := os.ReadFile(x.path(name))
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, f); err != nil || f.IDs == nil {
		// A corrupt index only costs the old refs.
		return &file{Next: 1, IDs: map[string]string{}}, nil
	}
	if f.Next < 1 {
		f.Next = 1
	}
	return f, nil
}

// Assign returns a ref for each id, reusing the number an id already has.
// The read-modify-write runs under a cross-process lock.
func (x *Index) Assign(ctx context.Context, ns Namespace, ids []string) ([]string, error) {
	if !ns.valid() {
		return nil, errors.New("invalid ref namespace")
	}
	name := ns.file()
	x.mu.Lock()
	defer x.mu.Unlock()
	if x.Dir != "" {
		release, err := lockfile.Acquire(ctx, filepath.Join(x.Dir, name+".lock"), 10*time.Second, 30*time.Second, nil)
		if err != nil {
			return nil, err
		}
		defer release()
	}
	f, err := x.load(name)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]int, len(f.IDs))
	for k, id := range f.IDs {
		if n, err := strconv.Atoi(k); err == nil {
			byID[id] = n
		}
	}
	out := make([]string, len(ids))
	for i, id := range ids {
		n, ok := byID[id]
		if !ok {
			n = f.Next
			f.Next++
			f.IDs[strconv.Itoa(n)] = id
			byID[id] = n
		}
		out[i] = Format(ns.Name(), ns.Kind, n)
	}
	if len(f.IDs) > MaxEntries {
		nums := make([]int, 0, len(f.IDs))
		for k := range f.IDs {
			n, _ := strconv.Atoi(k)
			nums = append(nums, n)
		}
		sort.Ints(nums)
		for _, n := range nums[:len(nums)-MaxEntries] {
			delete(f.IDs, strconv.Itoa(n))
		}
	}
	if x.Dir == "" {
		if x.mem == nil {
			x.mem = map[string]*file{}
		}
		x.mem[name] = f
		return out, nil
	}
	raw, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	if err := config.WritePrivate(x.path(name), raw); err != nil {
		return nil, err
	}
	return out, nil
}

// Resolve turns a ref into its namespace (including its kind) and id, for
// the given account: a ref named like the account is the account's own, any
// other name is one of its shared mailboxes. Anything that is not a ref is
// taken as a full id and returned with an empty namespace.
func (x *Index) Resolve(s, account string) (ns Namespace, id string, err error) {
	name, kind, n, ok := Parse(s)
	if !ok {
		return Namespace{}, s, nil
	}
	ns = Namespace{Account: account, Kind: kind}
	if name != account {
		ns.Mailbox = name
	}
	if !ns.valid() {
		return ns, "", ErrUnknownRef
	}
	x.mu.Lock()
	f, err := x.load(ns.file())
	x.mu.Unlock()
	if err != nil {
		return ns, "", err
	}
	id, found := f.IDs[strconv.Itoa(n)]
	if !found {
		return ns, "", ErrUnknownRef
	}
	return ns, id, nil
}

// Lookup returns the refs that ids already have in ns, without assigning
// new numbers: bulk commands report refs but must not push the agent's own
// refs out of the bounded index.
func (x *Index) Lookup(ns Namespace, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if !ns.valid() {
		return out, nil
	}
	x.mu.Lock()
	f, err := x.load(ns.file())
	x.mu.Unlock()
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	for k, id := range f.IDs {
		if !want[id] {
			continue
		}
		if n, err := strconv.Atoi(k); err == nil {
			out[id] = Format(ns.Name(), ns.Kind, n)
		}
	}
	return out, nil
}
