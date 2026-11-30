package cli

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

var apiMethods = map[string]bool{"GET": true, "POST": true, "PUT": true, "PATCH": true, "DELETE": true}

func (a *app) apiCommand() *cobra.Command {
	var data string
	var queries []string
	cmd := &cobra.Command{
		Use:   "api <METHOD> <path>",
		Short: lookupSpec("api").Summary,
		Long: "Raw request against Microsoft Graph v1.0, e.g. `m365 api GET /me/mailFolders`.\n\n" +
			"The guardrails still apply: a known path inherits its risk class, an unknown mutation\n" +
			"counts as send, DELETE always needs --force, and read-only mode allows only GET.\n" +
			"The response body is written to stdout unchanged.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			method := strings.ToUpper(args[0])
			path := args[1]
			if !apiMethods[method] {
				return api.New(api.KindUsage, a.t("api.bad_method", args[0]))
			}
			if !strings.HasPrefix(path, "/") {
				return api.New(api.KindUsage, a.t("api.bad_path", path))
			}
			escaped, rawQuery, err := parseAPIPath(path)
			if err != nil {
				return api.New(api.KindUsage, a.t("api.unsafe_path"))
			}
			path = escaped
			if rest, ok := strings.CutPrefix(path, "/v1.0/"); ok {
				path = "/" + rest
			}
			if strings.HasPrefix(path, "/beta/") || path == "/beta" {
				return api.New(api.KindUsage, a.t("api.beta_unsupported"))
			}

			acct := a.currentAccount(cmd)
			what := "api " + method + " " + path
			if a.res.ReadOnly(acct) && method != http.MethodGet {
				return api.New(api.KindRefused, a.t("refused.read_only_api", a.readOnlySource()))
			}
			class, leaves, _ := classifyAPI(method, path)
			if method == http.MethodDelete && (class == ClassWrite || class == ClassRead) {
				class = ClassDelete
			}
			if err := a.checkRisk(cmd, what, class, leaves, acct); err != nil {
				return err
			}
			if rawQuery != "" {
				path += "?" + rawQuery
			}
			t, err := a.resolveTarget(cmd)
			if err != nil {
				return err
			}

			q := url.Values{}
			for _, kv := range queries {
				k, v, ok := strings.Cut(kv, "=")
				if !ok || k == "" {
					return api.New(api.KindUsage, a.t("api.bad_query", kv))
				}
				q.Add(k, v)
			}
			body, err := a.readData(data)
			if err != nil {
				return err
			}
			req := api.Request{Method: method, Path: path, Query: q,
				Calendar: strings.Contains(strings.ToLower(path), "/calendar") || strings.Contains(strings.ToLower(path), "/events")}
			if body != nil {
				req.Body, req.ContentType = body, "application/json"
			}
			c, err := a.graphClient(cmd, t)
			if err != nil {
				return err
			}
			resp, err := c.Do(cmd.Context(), req)
			if err != nil {
				return err
			}
			if len(resp.Body) == 0 {
				return nil
			}
			a.stdout.Write(resp.Body)
			if resp.Body[len(resp.Body)-1] != '\n' {
				a.stdout.Write([]byte("\n"))
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&data, "data", "", "JSON body: literal, @file, or - for stdin")
	cmd.Flags().StringArrayVar(&queries, "query", nil, "query parameter k=v (repeatable)")
	return cmd
}

// readData returns the --data body: a literal, @file, or - for stdin. It
// must be valid JSON.
func (a *app) readData(data string) ([]byte, error) {
	if data == "" {
		return nil, nil
	}
	var raw []byte
	var err error
	switch {
	case data == "-":
		raw, err = io.ReadAll(a.stdin)
	case strings.HasPrefix(data, "@"):
		raw, err = os.ReadFile(data[1:])
	default:
		raw = []byte(data)
	}
	if err != nil {
		return nil, api.New(api.KindUsage, a.t("api.data_unreadable", err.Error()))
	}
	if !json.Valid(raw) {
		return nil, api.New(api.KindUsage, a.t("api.data_not_json"))
	}
	return raw, nil
}

// parseAPIPath returns the path exactly as it will be sent (escaped) and its
// query. It refuses anything a client or server could read differently from
// how it is classified: fragments (dropped by the HTTP client), backslashes,
// encoded slashes or backslashes, and "." or ".." segments, also encoded.
func parseAPIPath(p string) (escapedPath, rawQuery string, err error) {
	lower := strings.ToLower(p)
	if strings.ContainsAny(p, "#\\") || strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
		return "", "", errUnsafePath
	}
	u, err := url.Parse(p)
	if err != nil || u.Scheme != "" || u.Host != "" || u.Fragment != "" {
		return "", "", errUnsafePath
	}
	ep := u.EscapedPath()
	for _, seg := range strings.Split(ep, "/") {
		dec, derr := url.PathUnescape(seg)
		if derr != nil || dec == "." || dec == ".." {
			return "", "", errUnsafePath
		}
	}
	return ep, u.RawQuery, nil
}

var errUnsafePath = errors.New("unsafe api path")
