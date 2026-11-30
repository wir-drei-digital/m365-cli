// Package refs maps short refs such as "work/12" to immutable Graph ids.
//
// Listings show messages and events as <account|mailbox>/<n>. A small index
// per account or mailbox in the state directory remembers which id each
// number stands for. Full ids are accepted wherever a ref is.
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
	"time"

	"github.com/wir-drei-digital/m365-cli/internal/config"
	"github.com/wir-drei-digital/m365-cli/internal/lockfile"
)

// MaxEntries bounds an index; the oldest numbers are forgotten first.
const MaxEntries = 2000

// ErrUnknownRef means a ref looked like <name>/<n> but is not in the index.
var ErrUnknownRef = errors.New("unknown ref")

var refRe = regexp.MustCompile(`^([A-Za-z0-9][A-Za-z0-9._-]{0,63})/([1-9][0-9]{0,8})$`)

// Parse splits a ref into name and number. ok is false for anything that is
// not a ref (for example a full id).
func Parse(s string) (name string, n int, ok bool) {
	m := refRe.FindStringSubmatch(s)
	if m == nil {
		return "", 0, false
	}
	n, err := strconv.Atoi(m[2])
	if err != nil {
		return "", 0, false
	}
	return m[1], n, true
}

// Format builds a ref.
func Format(name string, n int) string { return name + "/" + strconv.Itoa(n) }

// Index stores the refs below Dir.
type Index struct {
	Dir string
}

type file struct {
	Next int               `json:"next"`
	IDs  map[string]string `json:"ids"`
}

func (x *Index) path(name string) string { return filepath.Join(x.Dir, name+".json") }

func (x *Index) load(name string) (*file, error) {
	f := &file{Next: 1, IDs: map[string]string{}}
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
func (x *Index) Assign(ctx context.Context, name string, ids []string) ([]string, error) {
	if !config.ValidName(name) {
		return nil, errors.New("invalid ref name")
	}
	release, err := lockfile.Acquire(ctx, filepath.Join(x.Dir, name+".lock"), 10*time.Second, 30*time.Second, nil)
	if err != nil {
		return nil, err
	}
	defer release()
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
		out[i] = Format(name, n)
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
	raw, err := json.Marshal(f)
	if err != nil {
		return nil, err
	}
	if err := config.WriteFileAtomic(x.path(name), raw); err != nil {
		return nil, err
	}
	return out, nil
}

// Resolve turns a ref into (name, id). Anything that is not a ref is taken
// as a full id and returned with an empty name.
func (x *Index) Resolve(s string) (name, id string, err error) {
	name, n, ok := Parse(s)
	if !ok {
		return "", s, nil
	}
	f, err := x.load(name)
	if err != nil {
		return "", "", err
	}
	id, found := f.IDs[strconv.Itoa(n)]
	if !found {
		return name, "", ErrUnknownRef
	}
	return name, id, nil
}
