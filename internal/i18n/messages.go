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
}
