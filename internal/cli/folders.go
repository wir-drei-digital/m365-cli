package cli

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

// Folders are addressed by path: levels separated by "/", a slash inside a
// name written as "\/" and a backslash as "\\". The first level may be a
// well-known name (inbox, archive, deleted, …); otherwise it is a
// top-level folder. Every level matches display names, ignoring case.

const folderSelect = "id,displayName,parentFolderId,childFolderCount,totalItemCount,unreadItemCount"

// maxFolderPages bounds the pages one folder listing follows (100 each).
const maxFolderPages = 20

type graphFolder struct {
	ID         string `json:"id"`
	Name       string `json:"displayName"`
	Parent     string `json:"parentFolderId"`
	ChildCount int    `json:"childFolderCount"`
	Total      int    `json:"totalItemCount"`
	Unread     int    `json:"unreadItemCount"`
}

// folderNode is a resolved folder: its id, its path and the id of its
// top-level ancestor (itself at the top), which tells whether it lies in
// Deleted Items.
type folderNode struct {
	ID       string        `json:"id"`
	Name     string        `json:"name"`
	Path     string        `json:"path"`
	Total    int           `json:"total"`
	Unread   int           `json:"unread"`
	Children []*folderNode `json:"children,omitempty"`

	top        string
	parentPath string
	childCount int
	// wellKnown is the Graph name when the path is exactly a well-known
	// name.
	wellKnown string
}

// splitFolderPath splits a path into its levels.
func splitFolderPath(p string) ([]string, error) {
	var segs []string
	var cur strings.Builder
	escaped := false
	for _, r := range p {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
		case r == '\\':
			escaped = true
		case r == '/':
			segs = append(segs, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(r)
		}
	}
	if escaped {
		cur.WriteRune('\\')
	}
	segs = append(segs, cur.String())
	for i, s := range segs {
		segs[i] = strings.TrimSpace(s)
		if segs[i] == "" {
			return nil, api.New(api.KindUsage, "")
		}
	}
	return segs, nil
}

// joinFolderPath is the inverse of splitFolderPath.
func joinFolderPath(segs []string) string {
	out := make([]string, len(segs))
	for i, s := range segs {
		s = strings.ReplaceAll(s, `\`, `\\`)
		out[i] = strings.ReplaceAll(s, "/", `\/`)
	}
	return strings.Join(out, "/")
}

func (s *mailSession) splitPath(p string) ([]string, error) {
	segs, err := splitFolderPath(p)
	if err != nil {
		return nil, api.New(api.KindUsage, s.a.t("folder.bad_path", p))
	}
	return segs, nil
}

// listFolders reads the folders below parent ("" for the top level),
// following nextLink.
func (s *mailSession) listFolders(parent string) ([]graphFolder, error) {
	path := "/mailFolders"
	if parent != "" {
		path = "/mailFolders/" + url.PathEscape(parent) + "/childFolders"
	}
	q := url.Values{"$select": {folderSelect}, "$top": {"100"}}
	var out []graphFolder
	for page := 1; ; page++ {
		resp, err := s.do("GET", path, q, nil)
		if err != nil {
			return nil, err
		}
		var list struct {
			Value    []graphFolder `json:"value"`
			NextLink string        `json:"@odata.nextLink"`
		}
		if err := s.decode(resp, "GET "+path, &list); err != nil {
			return nil, err
		}
		for _, f := range list.Value {
			if !validID(f.ID) {
				return nil, api.New(api.KindServer, s.a.t("mail.bad_id"))
			}
			out = append(out, f)
		}
		if list.NextLink == "" || page >= maxFolderPages {
			return out, nil
		}
		if q, err = nextQueryErr(s.a, list.NextLink); err != nil {
			return nil, err
		}
	}
}

// getFolder reads one folder by id or well-known name.
func (s *mailSession) getFolder(ref string) (graphFolder, error) {
	resp, err := s.do("GET", "/mailFolders/"+url.PathEscape(ref), url.Values{"$select": {folderSelect}}, nil)
	if err != nil {
		return graphFolder{}, err
	}
	var f graphFolder
	if err := s.decode(resp, "GET /mailFolders", &f); err != nil {
		return graphFolder{}, err
	}
	if !validID(f.ID) {
		return graphFolder{}, api.New(api.KindServer, s.a.t("mail.bad_id"))
	}
	return f, nil
}

// nodeOf builds the node of f below parent (nil for the top level).
func nodeOf(f graphFolder, parent *folderNode) *folderNode {
	n := &folderNode{ID: f.ID, Name: f.Name, Path: joinFolderPath([]string{f.Name}), Total: f.Total,
		Unread: f.Unread, top: f.ID, childCount: f.ChildCount}
	if parent != nil {
		n.parentPath, n.top = parent.Path, parent.top
		n.Path = parent.Path + "/" + n.Path
	}
	return n
}

// errMissingLevel marks a path level that does not exist.
var errMissingLevel = errors.New("missing folder level")

// pick finds name among folders; kind usage for none or several. A missing
// name also wraps errMissingLevel.
func (s *mailSession) pick(list []graphFolder, name, path string) (graphFolder, error) {
	var hits []graphFolder
	for _, f := range list {
		if strings.EqualFold(strings.TrimSpace(f.Name), name) {
			hits = append(hits, f)
		}
	}
	switch len(hits) {
	case 1:
		return hits[0], nil
	case 0:
		return graphFolder{}, &missingLevel{e: api.New(api.KindUsage, s.a.t("folder.not_found", path, name))}
	}
	return graphFolder{}, api.New(api.KindUsage, s.a.t("folder.ambiguous", path, name, len(hits)))
}

// missingLevel is the usage error of a level that does not exist.
type missingLevel struct{ e *api.Error }

func (m *missingLevel) Error() string   { return m.e.Message }
func (m *missingLevel) Unwrap() []error { return []error{m.e, errMissingLevel} }

// resolvePath finds the folder a path names.
func (s *mailSession) resolvePath(p string) (*folderNode, error) {
	segs, err := s.splitPath(p)
	if err != nil {
		return nil, err
	}
	n, _, err := s.walk(segs, p)
	return n, err
}

// walk resolves as many levels as exist. It returns the deepest folder found
// and how many levels that is; err is set when not every level exists (kind
// usage) or another error occurred.
func (s *mailSession) walk(segs []string, p string) (*folderNode, int, error) {
	var cur *folderNode
	start := 0
	if wk, ok := wellKnownFolders[strings.ToLower(segs[0])]; ok {
		f, err := s.getFolder(wk)
		if err != nil {
			return nil, 0, err
		}
		cur = nodeOf(f, nil)
		if len(segs) == 1 {
			cur.wellKnown = wk
		}
		start = 1
	}
	for i := start; i < len(segs); i++ {
		parent := ""
		if cur != nil {
			parent = cur.ID
		}
		list, err := s.listFolders(parent)
		if err != nil {
			return cur, i, err
		}
		f, err := s.pick(list, segs[i], p)
		if err != nil {
			return cur, i, err
		}
		cur = nodeOf(f, cur)
	}
	return cur, len(segs), nil
}

// resolveFolder turns a folder argument into something Graph accepts in a
// path or as destinationId: a well-known name as is, else the folder id.
func (s *mailSession) resolveFolder(name string) (string, error) {
	if wk, ok := wellKnownFolders[strings.ToLower(strings.TrimSpace(name))]; ok {
		return wk, nil
	}
	n, err := s.resolvePath(name)
	if err != nil {
		return "", err
	}
	return n.ID, nil
}

// deletedID is the id of Deleted Items, read once per session.
func (s *mailSession) deletedID() (string, error) {
	if s.deleted == "" {
		f, err := s.getFolder("deleteditems")
		if err != nil {
			return "", err
		}
		s.deleted = f.ID
	}
	return s.deleted, nil
}

// isUnderDeleted reports whether n is Deleted Items or lies below it.
func (s *mailSession) isUnderDeleted(n *folderNode) (bool, error) {
	if n.wellKnown == "deleteditems" {
		return true, nil
	}
	id, err := s.deletedID()
	if err != nil {
		return false, err
	}
	return n.top == id, nil
}

// destIsDeleted tells whether a destination argument is Deleted Items or
// below, without a request for well-known names.
func (s *mailSession) destIsDeleted(dest string) (bool, error) {
	if wk, ok := wellKnownFolders[strings.ToLower(strings.TrimSpace(dest))]; ok {
		return wk == "deleteditems", nil
	}
	n, err := s.resolvePath(dest)
	if err != nil {
		return false, err
	}
	return s.isUnderDeleted(n)
}

// isWellKnown reports whether n is one of the standard folders, which
// cannot be renamed, moved or deleted here.
func (s *mailSession) isWellKnown(n *folderNode) (bool, error) {
	if n.wellKnown != "" {
		return true, nil
	}
	if n.top != n.ID {
		return false, nil
	}
	for _, wk := range []string{"inbox", "sentitems", "drafts", "archive", "deleteditems", "junkemail"} {
		f, err := s.getFolder(wk)
		if err != nil {
			var e *api.Error
			if errors.As(err, &e) && e.Kind == api.KindNotFound {
				continue
			}
			return false, err
		}
		if f.ID == n.ID {
			return true, nil
		}
	}
	return false, nil
}

// folderTree reads every folder, depth first.
func (s *mailSession) folderTree() ([]*folderNode, error) {
	top, err := s.listFolders("")
	if err != nil {
		return nil, err
	}
	var build func(list []graphFolder, parent *folderNode) ([]*folderNode, error)
	build = func(list []graphFolder, parent *folderNode) ([]*folderNode, error) {
		var out []*folderNode
		for _, f := range list {
			n := nodeOf(f, parent)
			if f.ChildCount > 0 {
				kids, err := s.listFolders(f.ID)
				if err != nil {
					return nil, err
				}
				if n.Children, err = build(kids, n); err != nil {
					return nil, err
				}
			}
			out = append(out, n)
		}
		return out, nil
	}
	return build(top, nil)
}

// Commands.

func (a *app) mailFoldersCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "folders",
		Short: lookupSpec("mail folders").Summary,
		Long: "List every folder as a tree with its path. Paths separate levels with /; a slash\n" +
			"inside a name is written \\/. --counts adds total and unread messages.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail folders")
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			tree, err := s.folderTree()
			if err != nil {
				return err
			}
			counts := flagBool(cmd, "counts")
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Account string        `json:"account,omitempty"`
					Mailbox string        `json:"mailbox,omitempty"`
					Folders []*folderNode `json:"folders"`
				}{s.t.name, s.mb.alias, tree})
			}
			var walk func([]*folderNode, int)
			walk = func(list []*folderNode, depth int) {
				for _, n := range list {
					line := strings.Repeat("  ", depth) + n.Path
					if counts {
						line += " · " + a.t("folder.counts", n.Total, n.Unread)
					}
					a.println("%s", line)
					walk(n.Children, depth+1)
				}
			}
			walk(tree, 0)
			return nil
		},
	}
	cmd.Flags().Bool("counts", false, "show total and unread messages per folder")
	return cmd
}

func (a *app) mailFolderCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "folder",
		Short: "Create, rename, move and delete mail folders",
		RunE:  a.groupRunE,
	}
	cmd.AddCommand(a.folderCreateCommand(), a.folderRenameCommand(), a.folderMoveCommand(), a.folderDeleteCommand())
	return cmd
}

func (s *mailSession) printFolder(cmd *cobra.Command, msgKey string, n *folderNode, args ...any) error {
	if wantJSON(cmd) {
		return s.a.printJSON(struct {
			ID   string `json:"id"`
			Path string `json:"path"`
		}{n.ID, n.Path})
	}
	s.a.println("%s", s.a.t(msgKey, append([]any{n.Path}, args...)...))
	return nil
}

func (a *app) folderCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <path>",
		Short: lookupSpec("mail folder create").Summary,
		Long: "Create a folder. Its parent must exist unless --parents is given, which creates\n" +
			"every missing level. Example: m365 mail folder create Kunden/Muster --parents",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail folder create")
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			segs, err := s.splitPath(args[0])
			if err != nil {
				return err
			}
			cur, found, err := s.walk(segs, args[0])
			if found == len(segs) {
				return api.New(api.KindConflict, a.t("folder.exists", cur.Path))
			}
			if err != nil && !errors.Is(err, errMissingLevel) {
				return err
			}
			if found < len(segs)-1 && !flagBool(cmd, "parents") {
				return api.New(api.KindUsage, a.t("folder.need_parents", args[0], segs[found]))
			}
			if cur, err = s.createLevels(cur, segs[found:]); err != nil {
				return err
			}
			return s.printFolder(cmd, "folder.created", cur)
		},
	}
	cmd.Flags().Bool("parents", false, "create missing parent folders too")
	return cmd
}

// createLevels creates segs one below the other under cur (nil: the top
// level) and returns the last.
func (s *mailSession) createLevels(cur *folderNode, segs []string) (*folderNode, error) {
	for _, name := range segs {
		path := "/mailFolders"
		if cur != nil {
			path = "/mailFolders/" + url.PathEscape(cur.ID) + "/childFolders"
		}
		resp, err := s.do(http.MethodPost, path, nil, map[string]string{"displayName": name})
		if err != nil {
			return nil, err
		}
		var f graphFolder
		if err := s.decode(resp, "POST "+path, &f); err != nil {
			return nil, err
		}
		if !validID(f.ID) {
			return nil, api.New(api.KindServer, s.a.t("mail.bad_id"))
		}
		cur = nodeOf(f, cur)
	}
	return cur, nil
}

// changeable resolves a folder that may be renamed, moved or deleted: not a
// standard folder.
func (s *mailSession) changeable(p, what string) (*folderNode, error) {
	n, err := s.resolvePath(p)
	if err != nil {
		return nil, err
	}
	wk, err := s.isWellKnown(n)
	if err != nil {
		return nil, err
	}
	if wk {
		return nil, api.New(api.KindRefused, s.a.t("folder.well_known", what, n.Path))
	}
	return n, nil
}

func (a *app) folderRenameCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "rename <path> <new-name>",
		Short: lookupSpec("mail folder rename").Summary,
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail folder rename")
			name := strings.TrimSpace(args[1])
			if name == "" {
				return api.New(api.KindUsage, a.t("folder.bad_path", args[1]))
			}
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			n, err := s.changeable(args[0], spec.Command)
			if err != nil {
				return err
			}
			if _, err := s.do(http.MethodPatch, "/mailFolders/"+url.PathEscape(n.ID), nil, map[string]string{"displayName": name}); err != nil {
				return err
			}
			old := n.Path
			n.Path = joinFolderPath([]string{name})
			if n.parentPath != "" {
				n.Path = n.parentPath + "/" + n.Path
			}
			return s.printFolder(cmd, "folder.renamed", n, old)
		},
	}
}

func (a *app) folderMoveCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "move <path> --to <path>",
		Short: lookupSpec("mail folder move").Summary,
		Long: "Move a folder with everything in it below another folder. Moving into Deleted\n" +
			"Items is class delete and needs --force. Refused in proxy mode.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail folder move")
			to := flagString(cmd, "to")
			if strings.TrimSpace(to) == "" {
				return api.New(api.KindUsage, a.t("folder.need_to"))
			}
			class := spec.Class
			if wk, ok := wellKnownFolders[strings.ToLower(strings.TrimSpace(to))]; ok && wk == "deleteditems" {
				class = ClassDelete
			}
			s, _, err := a.openMail(cmd, spec.Command, class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			n, err := s.changeable(args[0], spec.Command)
			if err != nil {
				return err
			}
			dest, err := s.resolvePath(to)
			if err != nil {
				return err
			}
			if class != ClassDelete {
				del, err := s.isUnderDeleted(dest)
				if err != nil {
					return err
				}
				if del {
					if err := a.checkRisk(cmd, spec.Command, ClassDelete, spec.LeavesMailbox, a.currentAccount(cmd)); err != nil {
						return err
					}
				}
			}
			resp, err := s.do(http.MethodPost, "/mailFolders/"+url.PathEscape(n.ID)+"/move", nil, map[string]string{"destinationId": dest.ID})
			if err != nil {
				return err
			}
			var f graphFolder
			if err := s.decode(resp, "POST move", &f); err != nil {
				return err
			}
			moved := nodeOf(f, dest)
			return s.printFolder(cmd, "folder.moved", moved)
		},
	}
	cmd.Flags().String("to", "", "destination folder")
	return cmd
}

func (a *app) folderDeleteCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "delete <path>",
		Short: lookupSpec("mail folder delete").Summary,
		Long: "Move a folder with everything in it to Deleted Items. Needs --force. Folders that\n" +
			"are already in Deleted Items and the standard folders cannot be deleted here.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("mail folder delete")
			s, _, err := a.openMail(cmd, spec.Command, spec.Class, spec.LeavesMailbox, "")
			if err != nil {
				return err
			}
			n, err := s.changeable(args[0], spec.Command)
			if err != nil {
				return err
			}
			del, err := s.isUnderDeleted(n)
			if err != nil {
				return err
			}
			if del {
				return api.New(api.KindRefused, a.t("folder.in_deleted", n.Path))
			}
			if _, err := s.do(http.MethodPost, "/mailFolders/"+url.PathEscape(n.ID)+"/move", nil, map[string]string{"destinationId": "deleteditems"}); err != nil {
				return err
			}
			return s.printFolder(cmd, "folder.deleted", n)
		},
	}
}
