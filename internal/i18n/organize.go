package i18n

// Messages of folders, bulk commands, categories, rules and draft editing.
var organize = map[string]map[string]string{
	"api.folder_exists": {
		EN: "%s %s: a folder with this name already exists there",
		DE: "%s %s: dort gibt es schon einen Ordner mit diesem Namen",
	},

	// folders
	"folder.ambiguous": {
		EN: "folder path %q: %q matches %d folders at that level; rename one of them first",
		DE: "Ordnerpfad %q: %q passt auf %d Ordner auf dieser Ebene; benenne zuerst einen davon um",
	},
	"folder.bad_path": {
		EN: "invalid folder path %q: no level may be empty; separate levels with / and write a slash inside a name as \\/",
		DE: "ungültiger Ordnerpfad %q: keine Ebene darf leer sein; trenne Ebenen mit / und schreib einen Schrägstrich im Namen als \\/",
	},
	"folder.counts":  {EN: "%d messages, %d unread", DE: "%d Nachrichten, %d ungelesen"},
	"folder.created": {EN: "Folder created: %s", DE: "Ordner angelegt: %s"},
	"folder.deleted": {EN: "Folder %s moved to Deleted Items", DE: "Ordner %s in die gelöschten Elemente verschoben"},
	"folder.exists": {
		EN: "folder %s already exists",
		DE: "Ordner %s gibt es schon",
	},
	"folder.in_deleted": {
		EN: "folder %s is already in Deleted Items; deleting it there would be permanent, which this CLI does not do",
		DE: "Ordner %s liegt schon in den gelöschten Elementen; dort zu löschen wäre endgültig, und das macht dieses CLI nicht",
	},
	"folder.moved": {EN: "Folder moved: %s", DE: "Ordner verschoben: %s"},
	"folder.need_parents": {
		EN: "cannot create %s: the folder %q above it does not exist; add --parents to create the missing levels",
		DE: "%s lässt sich nicht anlegen: der Ordner %q darüber fehlt; mit --parents werden die fehlenden Ebenen angelegt",
	},
	"folder.need_to": {
		EN: "--to is missing: the folder to move it into",
		DE: "--to fehlt: der Ordner, in den er soll",
	},
	"folder.not_found": {
		EN: "folder path %q: there is no folder %q at that level; use inbox, sent, drafts, archive, deleted or junk, or a path from `m365 mail folders` (with --mailbox for a shared mailbox)",
		DE: "Ordnerpfad %q: auf dieser Ebene gibt es keinen Ordner %q; nimm inbox, sent, drafts, archive, deleted oder junk, oder einen Pfad aus `m365 mail folders` (mit --mailbox für ein freigegebenes Postfach)",
	},
	"folder.renamed": {EN: "Folder renamed: %s (was %s)", DE: "Ordner umbenannt: %s (vorher %s)"},
	"folder.well_known": {
		EN: "%s: %s is a standard folder and cannot be changed here",
		DE: "%s: %s ist ein Standardordner und lässt sich hier nicht ändern",
	},
}

func init() {
	for k, v := range organize {
		if _, dup := catalog[k]; dup {
			panic("i18n: duplicate key " + k)
		}
		catalog[k] = v
	}
}
