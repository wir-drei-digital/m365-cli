package cli

import (
	"errors"
	"reflect"
	"testing"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

func TestFolderPaths(t *testing.T) {
	for in, want := range map[string][]string{
		"Kunden/Muster":  {"Kunden", "Muster"},
		`a\/b/c`:         {"a/b", "c"},
		" inbox / News ": {"inbox", "News"},
		"Projekte":       {"Projekte"},
		`Back\\slash/x`:  {`Back\slash`, "x"},
	} {
		got, err := splitFolderPath(in)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "a//b", "/", "a/", " / x"} {
		_, err := splitFolderPath(in)
		var e *api.Error
		if !errors.As(err, &e) || e.Kind != api.KindUsage {
			t.Fatalf("%q: %v", in, err)
		}
	}
	if joinFolderPath([]string{"a/b", "c"}) != `a\/b/c` {
		t.Fatal(joinFolderPath([]string{"a/b", "c"}))
	}
}
