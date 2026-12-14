package i18n

// Messages of folders, bulk commands, categories, rules and draft editing.
var organize = map[string]map[string]string{
	"api.batch_missing": {
		EN: "%s %s: the batch answer did not include this request; it may or may not have been applied",
		DE: "%s %s: die Batch-Antwort enthielt diese Anfrage nicht; sie wurde vielleicht ausgeführt, vielleicht nicht",
	},
	"api.exists": {
		EN: "%s %s: this already exists (same name)",
		DE: "%s %s: das gibt es schon (gleicher Name)",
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
	"bulk.scan_cap": {
		EN: "stopped after scanning %d messages; for older ones run the same command again with --before %s",
		DE: "nach %d durchsuchten Mails angehalten; für ältere führe denselben Befehl nochmals mit --before %s aus",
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

	// draft edit
	"draft_edit.body_on_reply": {
		EN: "%s is a reply or forward (or that cannot be ruled out): its body holds the quoted original, which --body would replace; create a new one with `mail reply` or `mail forward` and the right text, and delete the old draft. Subject, recipients and attachments can be changed",
		DE: "%s ist eine Antwort oder Weiterleitung (oder das lässt sich nicht ausschliessen): der Text enthält das zitierte Original, das --body ersetzen würde; erstelle mit `mail reply` oder `mail forward` eine neue mit dem richtigen Text und lösche den alten Entwurf. Betreff, Empfänger und Anhänge lassen sich ändern",
	},
	"draft_edit.not_draft": {
		EN: "%s is not a draft; only drafts can be edited",
		DE: "%s ist kein Entwurf; ändern lassen sich nur Entwürfe",
	},
	"draft_edit.nothing": {
		EN: "say what to change: --to, --cc, --bcc, --subject, --body, --attach or --remove-attachment",
		DE: "sag, was sich ändern soll: --to, --cc, --bcc, --subject, --body, --attach oder --remove-attachment",
	},

	// rules
	"rules.actions_object": {EN: "actions must be a JSON object", DE: "actions muss ein JSON-Objekt sein"},
	"rules.bad_ref": {
		EN: "%q is neither a rule number nor a rule id; list them with `m365 rules`",
		DE: "%q ist weder eine Regelnummer noch eine Regel-ID; liste sie mit `m365 rules` auf",
	},
	"rules.created":  {EN: "Rule created: %s", DE: "Regel angelegt: %s"},
	"rules.deleted":  {EN: "Rule deleted: %s", DE: "Regel gelöscht: %s"},
	"rules.deletes":  {EN: "deletes", DE: "löscht"},
	"rules.disabled": {EN: "Rule switched off: %s", DE: "Regel ausgeschaltet: %s"},
	"rules.enabled":  {EN: "Rule switched on: %s", DE: "Regel eingeschaltet: %s"},
	"rules.file_too_big": {
		EN: "the rule file is larger than %d KB",
		DE: "die Regeldatei ist grösser als %d KB",
	},
	"rules.file_unreadable": {EN: "cannot read the rule file %s", DE: "die Regeldatei %s lässt sich nicht lesen"},
	"rules.forward_notice": {
		EN: "this rule sends mail to %s outside this mailbox on its own from now on; confirm with the person first",
		DE: "diese Regel schickt ab jetzt von selbst Mails an %s ausserhalb dieses Postfachs; kläre das zuerst mit der Person",
	},
	"rules.forwards_to": {EN: "forwards to %s", DE: "leitet weiter an %s"},
	"rules.has_error":   {EN: "has an error", DE: "fehlerhaft"},
	"rules.need_file":   {EN: "--file is missing: the rule as JSON, or - for stdin", DE: "--file fehlt: die Regel als JSON oder - für stdin"},
	"rules.no_actions": {
		EN: "the rule has no actions; a rule needs at least one (see Microsoft's messageRuleActions)",
		DE: "die Regel hat keine Aktionen; eine Regel braucht mindestens eine (siehe Microsofts messageRuleActions)",
	},
	"rules.no_folder": {
		EN: "folder %q does not exist; create it with `m365 mail folder create` or add --create-folders",
		DE: "Ordner %q gibt es nicht; lege ihn mit `m365 mail folder create` an oder ergänze --create-folders",
	},
	"rules.no_number": {
		EN: "there is no rule %d; there are %d (see `m365 rules`)",
		DE: "es gibt keine Regel %d; es gibt %d (siehe `m365 rules`)",
	},
	"rules.none":       {EN: "no inbox rules", DE: "keine Posteingangsregeln"},
	"rules.not_object": {EN: "the rule file is not a JSON object", DE: "die Regeldatei ist kein JSON-Objekt"},
	"rules.off":        {EN: "off", DE: "aus"},
	"rules.on":         {EN: "on", DE: "ein"},
	"rules.permanent_delete": {
		EN: "permanentDelete removes mail for good; this CLI never sets it, use delete (to Deleted Items) instead",
		DE: "permanentDelete entfernt Mails endgültig; dieses CLI setzt das nie, nimm stattdessen delete (in die gelöschten Elemente)",
	},
	"rules.read_only": {
		EN: "rule %q is read-only (managed elsewhere) and cannot be changed here",
		DE: "Regel %q ist schreibgeschützt (anderswo verwaltet) und lässt sich hier nicht ändern",
	},
	"rules.bad_recipient": {
		EN: "%s needs a list of {\"emailAddress\": {\"address\": \"…\"}} entries, each with an address",
		DE: "%s braucht eine Liste von {\"emailAddress\": {\"address\": \"…\"}}-Einträgen, jeder mit einer Adresse",
	},
	"rules.not_boolean": {
		EN: "%s must be true or false",
		DE: "%s muss true oder false sein",
	},
	"rules.unknown_recipients": {
		EN: "recipients this CLI cannot read",
		DE: "Empfänger, die dieses CLI nicht lesen kann",
	},
	"rules.unknown_action": {
		EN: "unknown rule action %q",
		DE: "unbekannte Regelaktion %q",
	},
	"rules.unknown_field": {
		EN: "unknown field %q in the rule; allowed: displayName, sequence, isEnabled, conditions, exceptions, actions",
		DE: "unbekanntes Feld %q in der Regel; erlaubt sind displayName, sequence, isEnabled, conditions, exceptions, actions",
	},
	"rules.updated":             {EN: "Rule changed: %s", DE: "Regel geändert: %s"},
	"rules.would_create_folder": {EN: "would create folder %s", DE: "würde Ordner %s anlegen"},
	"rules.would_save":          {EN: "would save this rule (class %s):", DE: "würde diese Regel speichern (Klasse %s):"},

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
