package i18n

// Messages of folders, bulk commands, categories, rules and draft editing.
var organize = map[string]map[string]string{
	"api.batch_missing": {
		EN: "%s %s: the batch answer did not include this request; it may or may not have been applied",
		DE: "%s %s: die Batch-Antwort enthielt diese Anfrage nicht; sie wurde vielleicht ausgeführt, vielleicht nicht",
	},
	"api.folder_exists": {
		EN: "%s %s: a folder with this name already exists there",
		DE: "%s %s: dort gibt es schon einen Ordner mit diesem Namen",
	},

	// bulk
	"bulk.archived": {EN: "archived %d of %d", DE: "%d von %d archiviert"},
	"bulk.bad_from": {
		EN: "--from %q is neither an address nor @domain",
		DE: "--from %q ist weder eine Adresse noch @domain",
	},
	"bulk.bad_limit": {
		EN: "--limit %d is out of range: 1 to %d",
		DE: "--limit %d liegt ausserhalb von 1 bis %d",
	},
	"bulk.categories_unchecked": {
		EN: "could not read the category list, so new names were not checked",
		DE: "die Kategorienliste liess sich nicht lesen, neue Namen sind darum nicht geprüft",
	},
	"bulk.categorize_what": {
		EN: "say what to change: --add, --remove or --clear",
		DE: "sag, was sich ändern soll: --add, --remove oder --clear",
	},
	"bulk.categorized": {EN: "categorized %d of %d", DE: "%d von %d kategorisiert"},
	"bulk.category_missing": {
		EN: "category %q is not in the category list; Outlook shows it without colour (add it with `m365 categories create`)",
		DE: "Kategorie %q fehlt in der Kategorienliste; Outlook zeigt sie ohne Farbe (anlegen mit `m365 categories create`)",
	},
	"bulk.deleted":     {EN: "moved %d of %d to Deleted Items", DE: "%d von %d in die gelöschten Elemente verschoben"},
	"bulk.failed_line": {EN: "failed: %s · %s · %s", DE: "fehlgeschlagen: %s · %s · %s"},
	"bulk.in_deleted": {
		EN: "some messages are already in Deleted Items; deleting them there would be permanent, which this CLI does not do",
		DE: "einige Nachrichten liegen schon in den gelöschten Elementen; dort zu löschen wäre endgültig, und das macht dieses CLI nicht",
	},
	"bulk.mark_flag":   {EN: "flagged", DE: "markiert (Flagge)"},
	"bulk.mark_read":   {EN: "read", DE: "gelesen"},
	"bulk.mark_unflag": {EN: "unflagged", DE: "ohne Flagge"},
	"bulk.mark_unread": {EN: "unread", DE: "ungelesen"},
	"bulk.marked":      {EN: "marked %d of %d as %s", DE: "%d von %d als %s markiert"},
	"bulk.mixed_mailboxes": {
		EN: "ref %s belongs to another mailbox than the first ref; one call works in one mailbox",
		DE: "Ref %s gehört zu einem anderen Postfach als die erste Ref; ein Aufruf arbeitet in einem Postfach",
	},
	"bulk.moved": {EN: "moved %d of %d to %s", DE: "%d von %d nach %s verschoben"},
	"bulk.need_target": {
		EN: "say which messages: refs, or a selector such as --from, --subject, --since or --search",
		DE: "sag, welche Nachrichten: Refs oder eine Auswahl wie --from, --subject, --since oder --search",
	},
	"bulk.partial": {
		EN: "%d of %d done, %d failed; stdout lists both",
		DE: "%d von %d erledigt, %d fehlgeschlagen; stdout listet beides",
	},
	"bulk.refs_and_selector": {
		EN: "give refs or a selector (--from, --subject, ...), not both",
		DE: "gib Refs oder eine Auswahl (--from, --subject, ...) an, nicht beides",
	},
	"bulk.remaining": {
		EN: "%d more match; run the same command again for the next ones",
		DE: "%d weitere passen; führe denselben Befehl nochmals aus für die nächsten",
	},
	"bulk.remaining_more": {
		EN: "more match than were counted; run the same command again for the next ones",
		DE: "es passen mehr, als gezählt wurden; führe denselben Befehl nochmals aus für die nächsten",
	},
	"bulk.search_dates": {
		EN: "--search cannot be combined with --since or --before (Microsoft does not allow it)",
		DE: "--search lässt sich nicht mit --since oder --before kombinieren (Microsoft erlaubt das nicht)",
	},
	"bulk.too_many_refs": {
		EN: "%d refs are more than %d per call",
		DE: "%d Refs sind mehr als %d pro Aufruf",
	},
	"bulk.warning":          {EN: "warning: %s", DE: "Hinweis: %s"},
	"bulk.would_categorize": {EN: "would categorize %d messages:", DE: "würde %d Nachrichten kategorisieren:"},
	"bulk.would_delete":     {EN: "would delete %d messages (move them to Deleted Items):", DE: "würde %d Nachrichten löschen (in die gelöschten Elemente verschieben):"},
	"bulk.would_mark":       {EN: "would mark %d messages as %s:", DE: "würde %d Nachrichten als %s markieren:"},
	"bulk.would_move":       {EN: "would move %d messages to %s:", DE: "würde %d Nachrichten nach %s verschieben:"},

	// categories
	"categories.bad_color": {
		EN: "unknown colour %q; use one of: %s",
		DE: "unbekannte Farbe %q; nimm eine von: %s",
	},
	"categories.created":   {EN: "Category created: %s (%s)", DE: "Kategorie angelegt: %s (%s)"},
	"categories.need_name": {EN: "the category name is missing", DE: "der Kategoriename fehlt"},
	"categories.none":      {EN: "no categories", DE: "keine Kategorien"},

	// senders
	"senders.domains": {EN: "domains:", DE: "Domains:"},
	"senders.head":    {EN: "%d messages in %s, by sender:", DE: "%d Nachrichten in %s, nach Absender:"},
	"senders.more": {
		EN: "more messages match; raise --limit (at most 5000) or narrow the selection",
		DE: "es passen mehr Nachrichten; erhöhe --limit (höchstens 5000) oder grenze die Auswahl ein",
	},

	// settings
	"settings.own_mailbox_only": {
		EN: "%s works only in the signed-in person's own mailbox; Microsoft allows no access to another mailbox's settings",
		DE: "%s geht nur im eigenen Postfach der angemeldeten Person; Microsoft erlaubt keinen Zugriff auf die Einstellungen eines anderen Postfachs",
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
