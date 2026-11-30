package i18n

// catalog maps message keys to their English and German text. German uses
// Swiss spelling ("ss", never the sharp s) and the informal "du". Neither
// language uses em dashes.
var catalog = map[string]map[string]string{
	// accounts
	"accounts.none": {
		EN: "No accounts configured. Run `m365 init` or `m365 auth login`.",
		DE: "Keine Konten eingerichtet. Führe `m365 init` oder `m365 auth login` aus.",
	},
	"accounts.signed_in":  {EN: "signed in", DE: "angemeldet"},
	"accounts.signed_out": {EN: "not signed in", DE: "nicht angemeldet"},

	// api: Graph client
	"api.bad_base": {
		EN: "invalid base URL %q",
		DE: "ungültige Basis-URL %q",
	},
	"api.bad_json": {
		EN: "%s: the response is not valid JSON",
		DE: "%s: die Antwort ist kein gültiges JSON",
	},
	"api.bad_method": {
		EN: "method %q is not allowed (GET, POST, PUT, PATCH, DELETE)",
		DE: "Methode %q ist nicht erlaubt (GET, POST, PUT, PATCH, DELETE)",
	},
	"api.bad_path": {
		EN: "the path must start with / (e.g. /me), got %q",
		DE: "der Pfad muss mit / beginnen (z. B. /me), erhalten: %q",
	},
	"api.bad_query": {
		EN: "--query wants k=v, got %q",
		DE: "--query erwartet k=v, erhalten: %q",
	},
	"api.beta_unsupported": {
		EN: "only Graph v1.0 is supported; give the path without /beta",
		DE: "nur Graph v1.0 wird unterstützt; gib den Pfad ohne /beta an",
	},
	"api.conflict": {
		EN: "%s %s: HTTP 412, the item changed since it was read; read it again and retry",
		DE: "%s %s: HTTP 412, das Element wurde seit dem Lesen geändert; lies es neu und versuche es nochmals",
	},
	"api.custom_base": {
		EN: "refusing to send credentials to %s; set M365_ALLOW_CUSTOM_BASE=1 if this is intentional",
		DE: "Zugangsdaten werden nicht an %s gesendet; setze M365_ALLOW_CUSTOM_BASE=1, wenn das Absicht ist",
	},
	"api.data_not_json": {
		EN: "--data is not valid JSON",
		DE: "--data ist kein gültiges JSON",
	},
	"api.data_unreadable": {
		EN: "cannot read --data: %s",
		DE: "--data kann nicht gelesen werden: %s",
	},
	"api.forbidden": {
		EN: "%s %s: HTTP 403, access denied; `m365 auth status` shows the granted scopes",
		DE: "%s %s: HTTP 403, Zugriff verweigert; `m365 auth status` zeigt die erteilten Berechtigungen",
	},
	"api.group_mailbox": {
		EN: "%s %s: this is a Microsoft 365 group, not a shared mailbox",
		DE: "%s %s: das ist eine Microsoft-365-Gruppe, kein freigegebenes Postfach",
	},
	"api.insecure_base": {
		EN: "refusing non-HTTPS base %s (only loopback addresses may use http)",
		DE: "Basis ohne HTTPS abgelehnt: %s (nur Loopback-Adressen dürfen http verwenden)",
	},
	"api.interrupted": {
		EN: "%s %s: interrupted before the request was sent; nothing was changed",
		DE: "%s %s: abgebrochen, bevor die Anfrage gesendet wurde; nichts wurde geändert",
	},
	"api.mailbox_no_access": {
		EN: "%s %s: no access to this mailbox, or permissions still propagating (up to 60 minutes)",
		DE: "%s %s: kein Zugriff auf dieses Postfach, oder die Berechtigungen werden noch verteilt (bis zu 60 Minuten)",
	},
	"api.not_found": {
		EN: "%s %s: HTTP %d, not found",
		DE: "%s %s: HTTP %d, nicht gefunden",
	},
	"api.outcome_unknown": {
		EN: "%s %s: the request may or may not have been applied (%s); verify before retrying",
		DE: "%s %s: unklar, ob die Anfrage ausgeführt wurde (%s); prüfe den Zustand, bevor du es nochmals versuchst",
	},
	"api.proxy_bad_url": {
		EN: "M365_URL must be an http or https URL, got %q",
		DE: "M365_URL muss eine http- oder https-URL sein, erhalten: %q",
	},
	"api.proxy_no_url": {
		EN: "proxy mode needs M365_URL (the proxy that adds the credential)",
		DE: "der Proxy-Modus braucht M365_URL (den Proxy, der die Zugangsdaten ergänzt)",
	},
	"api.rate_limited": {
		EN: "%s %s: rate limited by Microsoft 365 and retries are used up; try again after %s",
		DE: "%s %s: von Microsoft 365 gebremst, die Wiederholungen sind aufgebraucht; versuche es nach %s nochmals",
	},
	"api.redirect": {
		EN: "%s %s: HTTP %d redirect to %q refused; m365 never follows redirects",
		DE: "%s %s: Weiterleitung HTTP %d nach %q abgelehnt; m365 folgt nie Weiterleitungen",
	},
	"api.server": {
		EN: "%s %s: HTTP %d, Microsoft 365 server error",
		DE: "%s %s: HTTP %d, Serverfehler bei Microsoft 365",
	},
	"api.throttled_until": {
		EN: "%s %s: Microsoft 365 asked to wait until %s; try again after that",
		DE: "%s %s: Microsoft 365 verlangt eine Pause bis %s; versuche es danach nochmals",
	},
	"api.transport": {
		EN: "%s %s: network error (%s); safe to retry",
		DE: "%s %s: Netzwerkfehler (%s); ein neuer Versuch ist unbedenklich",
	},
	"api.unauthorized": {
		EN: "%s %s: HTTP 401, the sign-in is not valid; run `m365 auth login`",
		DE: "%s %s: HTTP 401, die Anmeldung ist ungültig; führe `m365 auth login` aus",
	},
	"api.unauthorized_proxy": {
		EN: "%s %s: HTTP 401 from the proxy; it has no valid credential for this account",
		DE: "%s %s: HTTP 401 vom Proxy; er hat keine gültigen Zugangsdaten für dieses Konto",
	},
	"api.validation": {
		EN: "%s %s: HTTP %d, the request was rejected",
		DE: "%s %s: HTTP %d, die Anfrage wurde abgelehnt",
	},

	// auth
	"auth.browser_failed": {
		EN: "The browser could not be opened; switching to the device code flow.",
		DE: "Der Browser liess sich nicht öffnen; wechsle zur Anmeldung mit Gerätecode.",
	},
	"auth.browser_opening": {
		EN: "Opening the browser for sign-in. If nothing happens, open this link:\n%s",
		DE: "Der Browser öffnet sich für die Anmeldung. Falls nichts passiert, öffne diesen Link:\n%s",
	},
	"auth.cache_unreadable": {
		EN: "the stored sign-in cannot be used; run `m365 auth logout`, then `m365 auth login`",
		DE: "die gespeicherte Anmeldung ist nicht verwendbar; führe `m365 auth logout` und dann `m365 auth login` aus",
	},
	"auth.choose_account": {
		EN: "several accounts are configured and none is the default; choose one with --account (%s)",
		DE: "mehrere Konten sind eingerichtet und keines ist Standard; wähle eines mit --account (%s)",
	},
	"auth.consent_need_tenant": {
		EN: "--tenant needs the tenant's domain or id, e.g. --tenant example.com",
		DE: "--tenant braucht die Domain oder ID des Mandanten, z. B. --tenant example.com",
	},
	"auth.consent_required": {
		EN: "an administrator has to consent to the permissions first; they can use the link from `m365 auth consent-url --tenant <domain>`",
		DE: "eine Administratorin oder ein Administrator muss den Berechtigungen zuerst zustimmen; den Link liefert `m365 auth consent-url --tenant <domain>`",
	},
	"auth.declined": {
		EN: "the sign-in was declined",
		DE: "die Anmeldung wurde abgelehnt",
	},
	"auth.device_code_blocked": {
		EN: "this tenant blocks sign-in with a device code; use the browser flow, over SSH port forwarding if needed",
		DE: "dieser Mandant blockiert die Anmeldung mit Gerätecode; nutze den Browser, wenn nötig über SSH-Portweiterleitung",
	},
	"auth.device_code_expired": {
		EN: "the device code expired before the sign-in was completed; run `m365 auth login` again",
		DE: "der Gerätecode ist abgelaufen, bevor die Anmeldung fertig war; führe `m365 auth login` nochmals aus",
	},
	"auth.expired": {
		EN: "the sign-in expired (unused for 90 days or revoked); sign in again with `m365 auth login`",
		DE: "die Anmeldung ist abgelaufen (90 Tage unbenutzt oder widerrufen); melde dich mit `m365 auth login` neu an",
	},
	"auth.interrupted": {
		EN: "interrupted while getting a token; nothing was changed",
		DE: "beim Holen des Tokens abgebrochen; nichts wurde geändert",
	},
	"auth.keychain_unusable": {
		EN: "the OS keychain is not reachable; set `m365 config set account.<name>.storage file` to store the sign-in in a 0600 file",
		DE: "der Schlüsselbund des Systems ist nicht erreichbar; setze `m365 config set account.<name>.storage file`, um die Anmeldung in einer 0600-Datei zu speichern",
	},
	"auth.lock_busy": {
		EN: "another m365 process is refreshing the sign-in; try again shortly",
		DE: "ein anderer m365-Prozess erneuert gerade die Anmeldung; versuche es gleich nochmals",
	},
	"auth.logged_in": {
		EN: "Signed in as %s (account %s, storage %s).",
		DE: "Angemeldet als %s (Konto %s, Speicher %s).",
	},
	"auth.logged_out": {
		EN: "Signed out of account %s; its tokens are removed from this machine.",
		DE: "Vom Konto %s abgemeldet; seine Tokens sind von diesem Rechner entfernt.",
	},
	"auth.login_failed": {
		EN: "the sign-in failed",
		DE: "die Anmeldung ist fehlgeschlagen",
	},
	"auth.login_timeout": {
		EN: "the sign-in was not completed in time or was cancelled",
		DE: "die Anmeldung wurde nicht rechtzeitig abgeschlossen oder abgebrochen",
	},
	"auth.network": {
		EN: "the sign-in service cannot be reached; safe to retry",
		DE: "der Anmeldedienst ist nicht erreichbar; ein neuer Versuch ist unbedenklich",
	},
	"auth.no_account": {
		EN: "no account is signed in; run `m365 auth login` (a human has to do this)",
		DE: "kein Konto ist angemeldet; führe `m365 auth login` aus (das muss ein Mensch tun)",
	},
	"auth.no_client_id": {
		EN: "no client id for account %s; set M365_CLIENT_ID or `m365 config set account.<name>.client_id <id>`",
		DE: "keine Client-ID für Konto %s; setze M365_CLIENT_ID oder `m365 config set account.<name>.client_id <id>`",
	},
	"auth.not_signed_in": {
		EN: "not signed in; run `m365 auth login` (a human has to do this)",
		DE: "nicht angemeldet; führe `m365 auth login` aus (das muss ein Mensch tun)",
	},
	"auth.not_signed_in_account": {
		EN: "account %s is not signed in; run `m365 auth login` (a human has to do this)",
		DE: "Konto %s ist nicht angemeldet; führe `m365 auth login` aus (das muss ein Mensch tun)",
	},
	"auth.scopes_changed": {
		EN: "the configuration now needs permissions the sign-in does not have (%s); run `m365 auth login`",
		DE: "die Konfiguration braucht jetzt Berechtigungen, die die Anmeldung nicht hat (%s); führe `m365 auth login` aus",
	},
	"auth.sign_in_again": {
		EN: "the sign-in is no longer valid; sign in again with `m365 auth login`",
		DE: "die Anmeldung ist nicht mehr gültig; melde dich mit `m365 auth login` neu an",
	},
	"auth.store_failed": {
		EN: "the token cache cannot be stored or read: %s",
		DE: "der Token-Speicher kann nicht geschrieben oder gelesen werden: %s",
	},
	"auth.token_failed": {
		EN: "getting a token failed: %s",
		DE: "das Holen eines Tokens ist fehlgeschlagen: %s",
	},
	"auth.wrong_account": {
		EN: "signed in as %s, but account %s is configured for %s; nothing was stored",
		DE: "angemeldet als %s, aber Konto %s ist für %s eingerichtet; nichts wurde gespeichert",
	},

	// config
	"config.bad_address": {
		EN: "%s needs an email address",
		DE: "%s braucht eine E-Mail-Adresse",
	},
	"config.bad_bool": {
		EN: "%s wants true or false, got %q",
		DE: "%s erwartet true oder false, erhalten: %q",
	},
	"config.bad_lang": {
		EN: "lang must be en or de, got %q",
		DE: "lang muss en oder de sein, erhalten: %q",
	},
	"config.bad_mode": {
		EN: "M365_MODE must be local or proxy, got %q",
		DE: "M365_MODE muss local oder proxy sein, erhalten: %q",
	},
	"config.bad_name": {
		EN: "%q is not a valid name (letters, digits, '.', '_', '-'; no '/')",
		DE: "%q ist kein gültiger Name (Buchstaben, Ziffern, '.', '_', '-'; kein '/')",
	},
	"config.bad_storage": {
		EN: "storage must be auto, keychain or file, got %q",
		DE: "storage muss auto, keychain oder file sein, erhalten: %q",
	},
	"config.bad_test_now": {
		EN: "M365_TEST_NOW must be an RFC 3339 time such as 2026-11-30T08:00:00+01:00, got %q",
		DE: "M365_TEST_NOW muss eine RFC-3339-Zeit wie 2026-11-30T08:00:00+01:00 sein, erhalten: %q",
	},
	"config.bad_timezone": {
		EN: "unknown timezone %q (use an IANA name such as Europe/Zurich)",
		DE: "unbekannte Zeitzone %q (verwende einen IANA-Namen wie Europe/Zurich)",
	},
	"config.corrupt": {
		EN: "the config file %s is corrupt: %s",
		DE: "die Konfigurationsdatei %s ist beschädigt: %s",
	},
	"config.empty_value": {
		EN: "%s needs a value",
		DE: "%s braucht einen Wert",
	},
	"config.no_such_account": {
		EN: "no account named %s; `m365 accounts` lists them",
		DE: "kein Konto namens %s; `m365 accounts` listet sie auf",
	},
	"config.saved": {
		EN: "%s saved",
		DE: "%s gespeichert",
	},
	"config.unknown_key": {
		EN: "unknown key %q; valid keys: %s",
		DE: "unbekannter Schlüssel %q; gültige Schlüssel: %s",
	},

	// init
	"init.aborted": {
		EN: "setup aborted (no more input)",
		DE: "Einrichtung abgebrochen (keine weitere Eingabe)",
	},
	"init.bad_mailbox": {
		EN: "Write alias=address, e.g. office=office@example.com, or leave empty.",
		DE: "Schreib Alias=Adresse, z. B. office=office@example.com, oder lass das Feld leer.",
	},
	"init.done": {
		EN: "Done. Signed in as %s, account %s is ready.",
		DE: "Fertig. Angemeldet als %s, Konto %s ist bereit.",
	},
	"init.needs_terminal": {
		EN: "init is interactive and needs a terminal; use `m365 config set` and `m365 auth login` instead",
		DE: "init ist interaktiv und braucht ein Terminal; verwende stattdessen `m365 config set` und `m365 auth login`",
	},
	"init.q_lang": {
		EN: "Language (en/de)",
		DE: "Sprache (en/de)",
	},
	"init.q_login": {
		EN: "Your Microsoft 365 login (email address)",
		DE: "Dein Microsoft-365-Login (E-Mail-Adresse)",
	},
	"init.q_mailbox": {
		EN: "Shared mailbox as alias=address (empty to finish)",
		DE: "Freigegebenes Postfach als Alias=Adresse (leer zum Beenden)",
	},
	"init.q_name": {
		EN: "Account name",
		DE: "Kontoname",
	},
	"init.q_send": {
		EN: "Allow sending mail (with --force per call)?",
		DE: "Versand von Mails erlauben (mit --force pro Aufruf)?",
	},

	// refused: guardrails
	"refused.force": {
		EN: "%s is a %s-class operation and needs --force; nothing was sent",
		DE: "%s gehört zur Klasse %s und braucht --force; nichts wurde gesendet",
	},
	"refused.policy_send": {
		EN: "%s would send, and sending is off for this account (policy.send is false); nothing was sent",
		DE: "%s würde senden, und der Versand ist für dieses Konto aus (policy.send ist false); nichts wurde gesendet",
	},
	"refused.proxy": {
		EN: "proxy mode does not allow %s; nothing was sent",
		DE: "der Proxy-Modus erlaubt %s nicht; nichts wurde gesendet",
	},
	"refused.proxy_admin": {
		EN: "proxy mode does not allow %s; sign-in and configuration belong to the proxy",
		DE: "der Proxy-Modus erlaubt %s nicht; Anmeldung und Konfiguration gehören zum Proxy",
	},
	"refused.proxyonly_build": {
		EN: "this is the proxyonly build; it cannot sign in or hold tokens",
		DE: "das ist der proxyonly-Build; er kann sich nicht anmelden und keine Tokens halten",
	},
	"refused.read_only": {
		EN: "read-only mode (%[2]s) allows only read commands, not %[1]s; nothing was sent",
		DE: "der Nur-Lesen-Modus (%[2]s) erlaubt nur lesende Befehle, nicht %[1]s; nichts wurde gesendet",
	},
	"refused.read_only_api": {
		EN: "read-only mode (%s): `m365 api` allows only GET; nothing was sent",
		DE: "Nur-Lesen-Modus (%s): `m365 api` erlaubt nur GET; nichts wurde gesendet",
	},

	// status hints
	"status.hint_client_id": {
		EN: "Set M365_CLIENT_ID or run `m365 config set account.%s.client_id <id>`.",
		DE: "Setze M365_CLIENT_ID oder führe `m365 config set account.%s.client_id <id>` aus.",
	},
	"status.hint_login": {
		EN: "Run `m365 auth login --account %s` (a human has to do this).",
		DE: "Führe `m365 auth login --account %s` aus (das muss ein Mensch tun).",
	},
	"status.hint_login_new": {
		EN: "Run `m365 init` or `m365 auth login` (a human has to do this).",
		DE: "Führe `m365 init` oder `m365 auth login` aus (das muss ein Mensch tun).",
	},
	"status.hint_proxy_url": {
		EN: "Set M365_URL to the proxy that adds the credential.",
		DE: "Setze M365_URL auf den Proxy, der die Zugangsdaten ergänzt.",
	},
	"status.hint_scopes": {
		EN: "Run `m365 auth login --account %s` to grant: %s.",
		DE: "Führe `m365 auth login --account %s` aus, um zu erteilen: %s.",
	},

	// usage
	"usage.need_subcommand": {
		EN: "%s needs a subcommand: %s",
		DE: "%s braucht einen Unterbefehl: %s",
	},
	"usage.unknown_command": {
		EN: "unknown command %q for %s; available: %s",
		DE: "unbekannter Befehl %q für %s; verfügbar: %s",
	},
	"api.userinfo": {
		EN: "a base URL must not contain a user name or password",
		DE: "eine Basis-URL darf keinen Benutzernamen und kein Passwort enthalten",
	},
	"api.unsafe_path": {
		EN: "the path must not contain '#', backslashes, encoded slashes or '.'/'..' segments",
		DE: "der Pfad darf weder '#', Backslashes, kodierte Schrägstriche noch '.'/'..'-Segmente enthalten",
	},
	"config.no_location": {
		EN: "no config location: set M365_CONFIG or HOME",
		DE: "kein Ort für die Konfiguration: setze M365_CONFIG oder HOME",
	},
	"config.bad_name_in_file": {
		EN: "the config file %s contains an invalid account or mailbox name %q (letters, digits, '.', '_', '-'; no '/')",
		DE: "die Konfigurationsdatei %s enthält einen ungültigen Konto- oder Postfachnamen %q (Buchstaben, Ziffern, '.', '_', '-'; kein '/')",
	},
	"config.alias_is_account": {
		EN: "the mailbox alias %q must differ from the account name",
		DE: "der Postfach-Alias %q muss sich vom Kontonamen unterscheiden",
	},
	"auth.authority_loopback_only": {
		EN: "M365_AUTHORITY_HOST is accepted only for loopback addresses (tests); sign-in always uses login.microsoftonline.com",
		DE: "M365_AUTHORITY_HOST wird nur für Loopback-Adressen akzeptiert (Tests); die Anmeldung läuft immer über login.microsoftonline.com",
	},
	"config.created_account": {
		EN: "created account %s",
		DE: "Konto %s angelegt",
	},
	"auth.keychain_fallback": {
		EN: "The OS keychain does not accept writes here; the sign-in is stored in a 0600 file instead: %s",
		DE: "Der Schlüsselbund des Systems nimmt hier nichts auf; die Anmeldung liegt stattdessen in einer 0600-Datei: %s",
	},

	// api: streamed downloads
	"api.body_too_large": {
		EN: "%s %s: the answer is larger than %d MB; it was not kept",
		DE: "%s %s: die Antwort ist grösser als %d MB; sie wurde nicht behalten",
	},
	"api.download_interrupted": {
		EN: "%s %s: the download broke off after %d bytes (%s); nothing was kept, safe to retry",
		DE: "%s %s: der Download brach nach %d Bytes ab (%s); nichts wurde behalten, ein neuer Versuch ist unbedenklich",
	},
	"api.download_stalled": {
		EN: "%s %s: no data arrived for too long after %d bytes; nothing was kept, safe to retry",
		DE: "%s %s: nach %d Bytes kamen zu lange keine Daten mehr; nichts wurde behalten, ein neuer Versuch ist unbedenklich",
	},
	"api.sink_failed": {
		EN: "cannot write the download: %s",
		DE: "der Download kann nicht geschrieben werden: %s",
	},

	// api: upload sessions
	"api.upload_throttled": {
		EN: "PUT %s: the upload was throttled by Microsoft 365; try again later",
		DE: "PUT %s: der Upload wurde von Microsoft 365 gebremst; versuche es später nochmals",
	},
	"api.upload_url_refused": {
		EN: "the upload URL from Graph points to %s, which is not a Microsoft mail host over HTTPS; nothing was uploaded",
		DE: "die Upload-URL von Graph zeigt auf %s, das ist kein Microsoft-Mailhost mit HTTPS; nichts wurde hochgeladen",
	},

	// contacts, people
	"contacts.more": {
		EN: "… only the first %d; more with --top (at most 50) or more words",
		DE: "… nur die ersten %d; mehr mit --top (höchstens 50) oder mehr Wörtern",
	},
	"contacts.none": {EN: "no contacts", DE: "keine Kontakte"},
	"people.none":   {EN: "no people found", DE: "keine Personen gefunden"},

	// event: calendar
	"event.all_day":       {EN: "all day", DE: "ganztägig"},
	"event.all_day_until": {EN: "all day until %s", DE: "ganztägig bis %s"},
	"event.all_day_no_duration": {
		EN: "an all-day event takes --end (the last day), not --duration",
		DE: "ein ganztägiger Termin nimmt --end (den letzten Tag), keine --duration",
	},
	"event.all_day_no_time": {
		EN: "an all-day event takes days without a time, e.g. --start 2026-12-01",
		DE: "ein ganztägiger Termin nimmt Tage ohne Uhrzeit, z. B. --start 2026-12-01",
	},
	"event.all_free": {EN: "free the whole time", DE: "die ganze Zeit frei"},
	"event.ambiguous_calendar": {
		EN: "calendar %q matches %d calendars; rename one in Outlook, or list them with `m365 api GET /me/calendars` and use the id with `m365 api`",
		DE: "Kalender %q passt auf %d Kalender; benenne einen in Outlook um, oder liste sie mit `m365 api GET /me/calendars` auf und nimm die ID mit `m365 api`",
	},
	"event.answer_not_sent":    {EN: "no answer was sent", DE: "es wurde keine Antwort gesendet"},
	"event.answer_sent":        {EN: "the organizer gets your answer", DE: "die organisierende Person erhält deine Antwort"},
	"event.answered_accept":    {EN: "Accepted %s", DE: "%s zugesagt"},
	"event.answered_decline":   {EN: "Declined %s", DE: "%s abgesagt"},
	"event.answered_tentative": {EN: "Tentatively accepted %s", DE: "%s mit Vorbehalt zugesagt"},
	"event.bad_answer": {
		EN: "the answer must be accept, decline or tentative, got %q",
		DE: "die Antwort muss accept, decline oder tentative sein, erhalten: %q",
	},
	"event.bad_duration": {
		EN: "cannot read the duration %q (e.g. 1h, 90m, 1h30m, 1:30; at most 14 days)",
		DE: "die Dauer %q ist unverständlich (z. B. 1h, 90m, 1h30m, 1:30; höchstens 14 Tage)",
	},
	"event.bad_id": {
		EN: "this is not a valid event id",
		DE: "das ist keine gültige Termin-ID",
	},
	"event.bad_interval": {
		EN: "--interval is %d, it must be between %d and %d minutes",
		DE: "--interval ist %d, es muss zwischen %d und %d Minuten liegen",
	},
	"event.bad_next_link": {
		EN: "Microsoft returned an unreadable link to the next page",
		DE: "Microsoft hat einen unlesbaren Link zur nächsten Seite geliefert",
	},
	"event.bad_range": {
		EN: "the range has %d days; it must be between 1 and %d",
		DE: "der Zeitraum hat %d Tage; er muss zwischen 1 und %d liegen",
	},
	"event.bad_times": {
		EN: "Microsoft returned times for this event that cannot be read",
		DE: "Microsoft hat für diesen Termin unlesbare Zeiten geliefert",
	},
	"event.bad_users": {
		EN: "give between 1 and %[2]d --user addresses, got %[1]d",
		DE: "gib zwischen 1 und %[2]d Adressen mit --user an, erhalten: %[1]d",
	},
	"event.cancelled": {EN: "cancelled", DE: "abgesagt"},
	"event.comment_no_notify": {
		EN: "--comment goes to the organizer, and --no-notify sends nothing; drop one of them",
		DE: "--comment geht an die organisierende Person, und --no-notify sendet nichts; lass eines davon weg",
	},
	"event.continues": {EN: "continues", DE: "Fortsetzung"},
	"event.conflict": {
		EN: "someone changed the event since it was read; nothing was changed. List it again (`m365 events`) and retry",
		DE: "jemand hat den Termin seit dem Lesen geändert; nichts wurde geändert. Liste ihn neu auf (`m365 events`) und versuche es nochmals",
	},
	"event.created": {EN: "Event created: %s · %s · %s", DE: "Termin eingetragen: %s · %s · %s"},
	"event.deleted": {EN: "Deleted %s", DE: "%s gelöscht"},
	"event.deleted_notified": {
		EN: "Exchange notifies the other people on the event.",
		DE: "Exchange benachrichtigt die anderen Personen auf dem Termin.",
	},
	"event.end_and_duration": {
		EN: "give either --end or --duration, not both",
		DE: "gib entweder --end oder --duration an, nicht beides",
	},
	"event.end_before_start": {
		EN: "the end must be after the start",
		DE: "das Ende muss nach dem Beginn liegen",
	},
	"event.end_needs_time": {
		EN: "--end needs a time, e.g. 15:00 or \"wednesday 10:00\"",
		DE: "--end braucht eine Uhrzeit, z. B. 15:00 oder \"mittwoch 10:00\"",
	},
	"event.freebusy_head": {EN: "Free/busy from %s to %s", DE: "Frei/gebucht vom %s bis %s"},
	"event.incomplete": {
		EN: "the range holds more than %d events and the list above is partial; narrow the range (--from, --to, --days)",
		DE: "der Zeitraum hat mehr als %d Termine und die Liste oben ist unvollständig; grenze den Zeitraum ein (--from, --to, --days)",
	},
	"event.incomplete_hits": {
		EN: "more than %d events match and the list above is partial; add words, narrow the range or raise --top (at most 50)",
		DE: "mehr als %d Termine passen und die Liste oben ist unvollständig; ergänze Wörter, grenze den Zeitraum ein oder erhöhe --top (höchstens 50)",
	},
	"event.incomplete_search": {
		EN: "the range holds more than %d events, only those were searched and the list above may miss some; narrow the range (--from, --to, --days)",
		DE: "der Zeitraum hat mehr als %d Termine, nur diese wurden durchsucht und in der Liste oben können welche fehlen; grenze den Zeitraum ein (--from, --to, --days)",
	},
	"event.is_series": {
		EN: "this is a whole series; add --series to change or delete all of it, or use the ref of one occurrence from `m365 events`",
		DE: "das ist eine ganze Serie; ergänze --series, um sie ganz zu ändern oder zu löschen, oder nimm die Ref eines einzelnen Termins aus `m365 events`",
	},
	"event.label_attendees": {EN: "Attendees", DE: "Teilnehmende"},
	"event.label_location":  {EN: "Location", DE: "Ort"},
	"event.label_online":    {EN: "Online meeting", DE: "Onlinebesprechung"},
	"event.list_hint": {
		EN: "Change: m365 event update <ref> --title \"…\". Answer an invitation: m365 event respond <ref> accept",
		DE: "Ändern: m365 event update <ref> --title \"…\". Einladung beantworten: m365 event respond <ref> accept",
	},
	"event.message_ref": {
		EN: "%s is a message ref; event commands take event refs such as work/e3 from `m365 events`",
		DE: "%s ist eine Mail-Ref; Terminbefehle nehmen Termin-Refs wie work/e3 aus `m365 events`",
	},
	"event.more": {
		EN: "… more events in this range; narrow it",
		DE: "… weitere Termine in diesem Zeitraum; grenze ihn ein",
	},
	"event.need_from_to": {
		EN: "give --from and --to, e.g. --from monday --to friday",
		DE: "gib --from und --to an, z. B. --from montag --to freitag",
	},
	"event.need_start": {
		EN: "--start is missing, e.g. --start \"tuesday 14:00\"",
		DE: "--start fehlt, z. B. --start \"dienstag 14:00\"",
	},
	"event.need_title": {
		EN: "the title is missing: m365 event create <title> --start …",
		DE: "der Titel fehlt: m365 event create <titel> --start …",
	},
	"event.no_calendar": {
		EN: "there is no calendar named %q; list the calendars with `m365 api GET /me/calendars` (their names are in name; for a shared mailbox use /users/<address>/calendars)",
		DE: "es gibt keinen Kalender namens %q; liste die Kalender mit `m365 api GET /me/calendars` auf (die Namen stehen in name; für ein freigegebenes Postfach /users/<address>/calendars)",
	},
	"event.no_etag": {
		EN: "Microsoft returned the event without an etag, so the change cannot be made safely; nothing was changed",
		DE: "Microsoft hat den Termin ohne Etag geliefert, darum lässt sich die Änderung nicht sicher machen; nichts wurde geändert",
	},
	"event.no_schedule": {EN: "no information: %s", DE: "keine Angaben: %s"},
	"event.none":        {EN: "no events", DE: "keine Termine"},
	"event.none_day":    {EN: "no events", DE: "keine Termine"},
	"event.not_attendee": {
		EN: "%d of the --remove-attendee addresses is not on the event; nothing was changed",
		DE: "%d der Adressen bei --remove-attendee steht nicht auf dem Termin; nichts wurde geändert",
	},
	"event.not_series": {
		EN: "--series applies to events of a series, and this one is single",
		DE: "--series gilt für Termine einer Serie, und dieser ist ein Einzeltermin",
	},
	"event.nothing_to_change": {
		EN: "nothing to change: give --title, --start, --end, --duration, --location, --body, --add-attendee or --remove-attendee",
		DE: "nichts zu ändern: gib --title, --start, --end, --duration, --location, --body, --add-attendee oder --remove-attendee an",
	},
	"event.online": {EN: "online", DE: "online"},
	"event.outcome_unknown": {
		EN: "the change may or may not have reached the calendar (and the people on it); look with `m365 events` before trying again",
		DE: "unklar, ob die Änderung im Kalender (und bei den Beteiligten) angekommen ist; schau mit `m365 events` nach, bevor du es nochmals versuchst",
	},
	"event.r_accepted":  {EN: "accepted", DE: "zugesagt"},
	"event.r_declined":  {EN: "declined", DE: "abgesagt"},
	"event.r_open":      {EN: "not answered", DE: "nicht beantwortet"},
	"event.r_tentative": {EN: "tentative", DE: "mit Vorbehalt"},
	"event.range":       {EN: "%s to %s", DE: "%s bis %s"},
	"event.readback_failed": {
		EN: "the event was created as %s, but reading it back failed: %s",
		DE: "der Termin wurde als %s eingetragen, aber das Zurücklesen ist fehlgeschlagen: %s",
	},
	"event.s_busy":        {EN: "busy", DE: "gebucht"},
	"event.s_elsewhere":   {EN: "working elsewhere", DE: "anderswo tätig"},
	"event.s_free":        {EN: "free", DE: "frei"},
	"event.s_oof":         {EN: "out of office", DE: "abwesend"},
	"event.s_tentative":   {EN: "tentative", DE: "mit Vorbehalt"},
	"event.series":        {EN: "series", DE: "Serie"},
	"event.span_all_day":  {EN: "%s, all day", DE: "%s, ganztägig"},
	"event.span_all_days": {EN: "%s to %s, all day", DE: "%s bis %s, ganztägig"},
	"event.start_needs_time": {
		EN: "--start needs a time, e.g. \"tuesday 14:00\"; or add --all-day",
		DE: "--start braucht eine Uhrzeit, z. B. \"dienstag 14:00\"; oder ergänze --all-day",
	},
	"event.to_and_days": {
		EN: "give either --to or --days, not both",
		DE: "gib entweder --to oder --days an, nicht beides",
	},
	"event.today":    {EN: "today, %s", DE: "heute, %s"},
	"event.tomorrow": {EN: "tomorrow, %s", DE: "morgen, %s"},
	"event.too_long": {
		EN: "an event can last at most 14 days; for longer use --all-day",
		DE: "ein Termin dauert höchstens 14 Tage; für längere nimm --all-day",
	},
	"event.unknown_ref": {
		EN: "unknown ref %s; list the events again (`m365 events`) or use the full id",
		DE: "unbekannte Ref %s; liste die Termine neu auf (`m365 events`) oder nimm die volle ID",
	},
	"event.updated":        {EN: "Event updated: %s · %s · %s", DE: "Termin geändert: %s · %s · %s"},
	"event.what_attendees": {EN: "%s of an event with attendees", DE: "%s eines Termins mit Teilnehmenden"},
	"event.what_notifies":  {EN: "%s, which notifies the other people on the event,", DE: "%s, das die anderen Personen auf dem Termin benachrichtigt,"},
	"event.working_hours":  {EN: "working hours %s %s-%s", DE: "Arbeitszeit %s %s-%s"},

	// mail
	"mail.ambiguous_folder": {
		EN: "folder %q matches %d folders; use a well-known name (inbox, sent, drafts, archive, deleted, junk) or rename one",
		DE: "Ordner %q passt auf %d Ordner; nimm einen Standardnamen (inbox, sent, drafts, archive, deleted, junk) oder benenne einen um",
	},
	"mail.attach_failed": {
		EN: "draft %s was saved, but attaching %s failed: %s",
		DE: "Entwurf %s ist gespeichert, aber das Anhängen von %s ist fehlgeschlagen: %s",
	},
	"mail.attach_too_big": {
		EN: "the attachments add up to %d MB, more than the limit of %d MB; nothing was sent",
		DE: "die Anhänge ergeben zusammen %d MB, mehr als die Grenze von %d MB; nichts wurde gesendet",
	},
	"mail.attach_unreadable": {
		EN: "cannot read the file to attach: %s",
		DE: "die anzuhängende Datei kann nicht gelesen werden: %s",
	},
	"mail.bad_attachment_number": {
		EN: "the attachment number must be 1 or more, got %q; `m365 mail attachment <ref>` lists them",
		DE: "die Nummer des Anhangs muss 1 oder grösser sein, erhalten: %q; `m365 mail attachment <ref>` listet sie auf",
	},
	"mail.bad_date": {
		EN: "cannot read the date %q (e.g. today, monday, -7, 2026-11-01, 1.11.)",
		DE: "das Datum %q ist unverständlich (z. B. heute, montag, -7, 2026-11-01, 1.11.)",
	},
	"mail.bad_id": {
		EN: "this is not a valid message id",
		DE: "das ist keine gültige Nachrichten-ID",
	},
	"mail.bad_max_chars": {
		EN: "--max-chars must be between 1 and %[2]d, got %[1]d",
		DE: "--max-chars muss zwischen 1 und %[2]d liegen, erhalten: %[1]d",
	},
	"mail.bad_output": {
		EN: "--output %q: the directory does not exist",
		DE: "--output %q: das Verzeichnis existiert nicht",
	},
	"mail.bad_recipient": {
		EN: "%s needs addresses such as someone@example.com or \"Name <someone@example.com>\"",
		DE: "%s braucht Adressen wie someone@example.com oder \"Name <someone@example.com>\"",
	},
	"mail.bad_top": {
		EN: "--top must be between 1 and %[2]d, got %[1]d",
		DE: "--top muss zwischen 1 und %[2]d liegen, erhalten: %[1]d",
	},
	"mail.body_not_utf8": {
		EN: "the body from %s is not UTF-8 text",
		DE: "der Text aus %s ist kein UTF-8-Text",
	},
	"mail.body_twice": {
		EN: "give the text either with --body or with --body-file, not both",
		DE: "gib den Text entweder mit --body oder mit --body-file an, nicht beides",
	},
	"mail.body_unreadable": {
		EN: "cannot read the body from %s",
		DE: "der Text kann nicht aus %s gelesen werden",
	},
	"mail.draft_saved": {
		EN: "Draft saved: %s · to %s · %s",
		DE: "Entwurf gespeichert: %s · an %s · %s",
	},
	"mail.event_ref": {
		EN: "%s is an event ref; mail commands take message refs such as work/12 from `m365 mail list`",
		DE: "%s ist eine Termin-Ref; Mailbefehle nehmen Mail-Refs wie work/12 aus `m365 mail list`",
	},
	"mail.file_exists": {
		EN: "attachment %d: a file with its name already exists in %s; add --overwrite to replace it, or choose another --output",
		DE: "Anhang %d: in %s gibt es schon eine Datei mit diesem Namen; ergänze --overwrite, um sie zu ersetzen, oder wähle ein anderes --output",
	},
	"mail.flagged":         {EN: "flagged", DE: "markiert"},
	"mail.has_attachments": {EN: "attachments", DE: "Anhänge"},
	"mail.hint_reply": {
		EN: "Reply as a draft: m365 mail reply %s --body \"…\"",
		DE: "Antworten als Entwurf: m365 mail reply %s --body \"…\"",
	},
	"mail.hint_send": {
		EN: "Send once approved: m365 mail send %s --force",
		DE: "Abschicken, wenn freigegeben: m365 mail send %s --force",
	},
	"mail.inline":            {EN: "inline", DE: "eingebettet"},
	"mail.kind_item":         {EN: "attached message, saved as .eml", DE: "angehängte Nachricht, gespeichert als .eml"},
	"mail.kind_reference":    {EN: "link", DE: "Link"},
	"mail.label_attachments": {EN: "Attachments", DE: "Anhänge"},
	"mail.label_cc":          {EN: "Cc", DE: "Cc"},
	"mail.label_date":        {EN: "Date", DE: "Datum"},
	"mail.label_from":        {EN: "From", DE: "Von"},
	"mail.label_subject":     {EN: "Subject", DE: "Betreff"},
	"mail.label_to":          {EN: "To", DE: "An"},
	"mail.list_hint": {
		EN: "Read: m365 mail read <ref>. Reply as a draft: m365 mail reply <ref> --body \"…\"",
		DE: "Lesen: m365 mail read <ref>. Antworten als Entwurf: m365 mail reply <ref> --body \"…\"",
	},
	"mail.mark_one": {
		EN: "give exactly one of --read, --unread, --flag, --unflag",
		DE: "gib genau eines von --read, --unread, --flag, --unflag an",
	},
	"mail.marked_flag":   {EN: "%s flagged", DE: "%s markiert"},
	"mail.marked_read":   {EN: "%s marked as read", DE: "%s als gelesen markiert"},
	"mail.marked_unflag": {EN: "%s unflagged", DE: "%s nicht mehr markiert"},
	"mail.marked_unread": {EN: "%s marked as unread", DE: "%s als ungelesen markiert"},
	"mail.more": {
		EN: "… only the newest %d; more with --top (at most 50)",
		DE: "… nur die neusten %d; mehr mit --top (höchstens 50)",
	},
	"mail.moved": {EN: "%s moved to %s", DE: "%s verschoben nach %s"},
	"mail.need_body": {
		EN: "the text is missing: give --body or --body-file",
		DE: "der Text fehlt: gib --body oder --body-file an",
	},
	"mail.need_folder": {
		EN: "--folder is missing (inbox, archive, deleted, junk, or a folder name)",
		DE: "--folder fehlt (inbox, archive, deleted, junk oder ein Ordnername)",
	},
	"mail.need_recipient": {
		EN: "at least one recipient is needed: --to",
		DE: "es braucht mindestens einen Empfänger: --to",
	},
	"mail.need_subject": {
		EN: "the subject is missing: give --subject",
		DE: "der Betreff fehlt: gib --subject an",
	},
	"mail.no_attachments": {EN: "no attachments", DE: "keine Anhänge"},
	"mail.no_folder": {
		EN: "there is no top-level folder named %q; use inbox, sent, drafts, archive, deleted or junk, or list the folders with `m365 api GET /me/mailFolders` (their names are in displayName; for a shared mailbox use /users/<address>/mailFolders)",
		DE: "es gibt keinen Ordner der obersten Ebene namens %q; nimm inbox, sent, drafts, archive, deleted oder junk, oder liste die Ordner mit `m365 api GET /me/mailFolders` auf (die Namen stehen in displayName; für ein freigegebenes Postfach /users/<address>/mailFolders)",
	},
	"mail.no_subject": {EN: "(no subject)", DE: "(ohne Betreff)"},
	"mail.no_such_attachment": {
		EN: "there is no attachment %d; the message has %d",
		DE: "es gibt keinen Anhang %d; die Nachricht hat %d",
	},
	"mail.no_text": {EN: "(no text)", DE: "(kein Text)"},
	"mail.none":    {EN: "no messages", DE: "keine Nachrichten"},
	"mail.ref_other_mailbox": {
		EN: "%s belongs to another mailbox than --mailbox %s; leave out --mailbox",
		DE: "%s gehört zu einem anderen Postfach als --mailbox %s; lass --mailbox weg",
	},
	"mail.reference_no_link": {
		EN: "this attachment is a link, but Microsoft did not return its address; open the message in Outlook",
		DE: "dieser Anhang ist ein Link, aber Microsoft hat seine Adresse nicht geliefert; öffne die Nachricht in Outlook",
	},
	"mail.refs_unreadable": {
		EN: "the ref index cannot be used: %s",
		DE: "der Ref-Index ist nicht verwendbar: %s",
	},
	"mail.saved": {EN: "Saved %s (%d bytes)", DE: "Gespeichert: %s (%d Bytes)"},
	"mail.search_empty": {
		EN: "give at least one search word",
		DE: "gib mindestens ein Suchwort an",
	},
	"mail.send_outcome_unknown": {
		EN: "sending may or may not have happened (the connection broke after the request left); look in Sent Items before sending again",
		DE: "unklar, ob die Mail verschickt wurde (die Verbindung brach ab, nachdem die Anfrage weg war); schau in den gesendeten Elementen nach, bevor du nochmals sendest",
	},
	"mail.send_ref_no_compose": {
		EN: "mail send <ref> sends the draft as it is; %s does not apply (edit the draft, or send a new message without <ref>)",
		DE: "mail send <ref> schickt den Entwurf unverändert; %s passt hier nicht (bearbeite den Entwurf oder sende eine neue Nachricht ohne <ref>)",
	},
	"mail.sent":      {EN: "Sent to %s · %s", DE: "Gesendet an %s · %s"},
	"mail.sent_ref":  {EN: "Sent %s", DE: "%s gesendet"},
	"mail.to_prefix": {EN: "to %s", DE: "an %s"},
	"mail.too_long": {
		EN: "the text has %d characters, over the limit of %d; raise it with --max-chars (up to %d); nothing was printed",
		DE: "der Text hat %d Zeichen, mehr als die Grenze von %d; erhöhe sie mit --max-chars (bis %d); nichts wurde ausgegeben",
	},
	"mail.too_long_max": {
		EN: "the text has %d characters, more than the maximum of %d; nothing was printed",
		DE: "der Text hat %d Zeichen, mehr als das Maximum von %d; nichts wurde ausgegeben",
	},
	"mail.unknown_mailbox": {
		EN: "unknown mailbox %q; add it with `m365 config set account.%s.mailboxes.<alias> <address>`",
		DE: "unbekanntes Postfach %q; ergänze es mit `m365 config set account.%s.mailboxes.<alias> <address>`",
	},
	"mail.unknown_ref": {
		EN: "unknown ref %s; list the messages again (`m365 mail list`) or use the full id",
		DE: "unbekannter Ref %s; liste die Nachrichten neu auf (`m365 mail list`) oder nimm die volle ID",
	},
	"mail.unnamed": {EN: "(no name)", DE: "(ohne Namen)"},
	"mail.unread":  {EN: "unread", DE: "ungelesen"},
	"mail.write_failed": {
		EN: "attachment %d cannot be written to %s: %s",
		DE: "Anhang %d kann nicht nach %s geschrieben werden: %s",
	},
}
