package cli

import (
	"bytes"
	"encoding/json"
	"fmt"

	"github.com/spf13/cobra"
)

// SchemaVersion is the version of every --json document. New optional
// fields may appear under the same version; consumers ignore unknown ones.
const SchemaVersion = 1

// printJSON writes v as one line of JSON with schema_version first. v must
// marshal to a JSON object.
func (a *app) printJSON(v any) error {
	raw, err := marshal(v)
	if err != nil {
		return err
	}
	if len(raw) < 2 || raw[0] != '{' {
		return fmt.Errorf("printJSON: %T is not an object", v)
	}
	out := []byte(fmt.Sprintf(`{"schema_version":%d`, SchemaVersion))
	// Splice the object's fields, in their own order, after schema_version.
	if len(raw) > 2 {
		out = append(out, ',')
		out = append(out, raw[1:len(raw)-1]...)
	}
	out = append(out, '}', '\n')
	_, err = a.stdout.Write(out)
	return err
}

func wantJSON(cmd *cobra.Command) bool { return flagBool(cmd, "json") }

func (a *app) println(format string, args ...any) {
	fmt.Fprintf(a.stdout, format+"\n", args...)
}

// marshal is json.Marshal without HTML escaping: output goes to terminals
// and agents, not into HTML, and "<id>" should read as "<id>".
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}
