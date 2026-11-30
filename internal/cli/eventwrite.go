package cli

import (
	"errors"
	"net/http"
	"strings"

	"github.com/spf13/cobra"

	"github.com/wir-drei-digital/m365-cli/internal/api"
)

// The event group: create, update, delete, respond. Every change goes to
// the calendar of the account or of a shared mailbox and is refused in proxy
// mode. Anything that tells other people (invitations, updates,
// cancellations, answers) is class send.

func (a *app) eventCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "event",
		Short: "Create, change, delete and answer calendar events",
		Long: "Events are shown as refs such as work/e3 (office/e1 in a shared mailbox's calendar);\n" +
			"every command that takes a ref also takes a full event id. Anything that notifies\n" +
			"other people (attendees, cancellations, answers to invitations) is class send and\n" +
			"needs --force and policy.send.",
		RunE: a.groupRunE,
	}
	cmd.AddCommand(a.eventCreateCommand(), a.eventUpdateCommand(), a.eventDeleteCommand(), a.eventRespondCommand())
	return cmd
}

// eventErr gives event writes their own wording for a lost race (412) and
// for a write whose outcome is unknown; the kind stays.
func (a *app) eventErr(err error) error {
	var e *api.Error
	if !errors.As(err, &e) {
		return err
	}
	switch e.Kind {
	case api.KindConflict:
		return &api.Error{Kind: e.Kind, Status: e.Status, Details: e.Details, Message: a.t("event.conflict")}
	case api.KindOutcomeUnknown:
		return &api.Error{Kind: e.Kind, Status: e.Status, Details: e.Details, Message: a.t("event.outcome_unknown")}
	}
	return err
}

// attendeeJSON is an attendee as Graph takes it.
func attendeeJSON(name, addr, typ string) map[string]any {
	if typ == "" {
		typ = "required"
	}
	return map[string]any{"emailAddress": map[string]string{"name": name, "address": addr}, "type": typ}
}

// spanLabel is "Tue 01.12.2026 14:00-15:00" or "Tue 01.12.2026, all day".
func (a *app) spanLabel(v eventView) string {
	if v.start.IsZero() || v.end.IsZero() {
		return "?"
	}
	if v.AllDay {
		last := v.end.AddDate(0, 0, -1)
		if daysBetween(v.start, last) <= 0 {
			return a.t("event.span_all_day", a.dayLabel(v.start))
		}
		return a.t("event.span_all_days", a.dayLabel(v.start), a.dayLabel(last))
	}
	end := v.end.Format("15:04")
	if daysBetween(v.start, v.end) != 0 {
		end = a.dayLabel(v.end) + " " + end
	}
	return a.dayLabel(v.start) + " " + v.start.Format("15:04") + "-" + end
}

// reportEvent prints a created or changed event.
func (s *mailSession) reportEvent(cmd *cobra.Command, v eventView, action string) error {
	a := s.a
	if wantJSON(cmd) {
		return a.printJSON(struct {
			eventView
			Action string `json:"action"`
		}{v, action})
	}
	subj := v.Subject
	if subj == "" {
		subj = a.t("mail.no_subject")
	}
	a.println("%s", a.t("event."+action, v.Ref, a.spanLabel(v), subj))
	if v.Location != "" {
		a.println("%s: %s", a.t("event.label_location"), v.Location)
	}
	if len(v.Attendees) > 0 {
		var list []string
		for _, at := range v.Attendees {
			var g graphAddress
			g.EmailAddress.Name, g.EmailAddress.Address = at.Name, at.Address
			list = append(list, formatAddress(g))
		}
		a.println("%s: %s", a.t("event.label_attendees"), strings.Join(list, ", "))
	}
	if v.OnlineMeetingURL != "" {
		a.println("%s: %s", a.t("event.label_online"), v.OnlineMeetingURL)
	}
	return nil
}

// eventSpan reads an event's current times.
func (a *app) eventSpan(e graphEvent) (span, bool) {
	loc := a.location()
	s, ok1 := parseGraphTime(e.Start, loc)
	en, ok2 := parseGraphTime(e.End, loc)
	return span{start: s.In(loc), end: en.In(loc), allDay: e.IsAllDay}, ok1 && ok2
}

// seriesTarget applies --series: an occurrence stands for itself unless
// --series asks for the whole series; a series master needs --series.
func (s *mailSession) seriesTarget(e graphEvent, series bool) (graphEvent, error) {
	occurrence := e.Type == "occurrence" || e.Type == "exception"
	switch {
	case e.Type == "seriesMaster" && !series:
		return e, api.New(api.KindUsage, s.a.t("event.is_series"))
	case series && occurrence:
		if !validID(e.SeriesMasterID) {
			return e, api.New(api.KindServer, s.a.t("event.bad_id"))
		}
		return s.getEvent(e.SeriesMasterID)
	case series && e.Type != "seriesMaster":
		return e, api.New(api.KindUsage, s.a.t("event.not_series"))
	}
	return e, nil
}

func (a *app) eventCreateCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "create <title...> --start <when>",
		Short: lookupSpec("event create").Summary,
		Long: "Create an event in the main calendar (or --calendar, or a shared mailbox's with\n" +
			"--mailbox). Times are in the configured timezone: --start \"tuesday 14:00\", --end 15:00\n" +
			"or --duration 1h30m; without either the event lasts an hour. --all-day takes days:\n" +
			"--start 2026-12-01 [--end 2026-12-03] (the last day). With --attendee the event is an\n" +
			"invitation and Exchange sends it: class send, needs --force and policy.send.",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("event create")
			title := strings.TrimSpace(strings.Join(args, " "))
			if title == "" {
				return api.New(api.KindUsage, a.t("event.need_title"))
			}
			att, err := a.recipients(cmd, "attendee")
			if err != nil {
				return err
			}
			class, what := createClass(len(att)), spec.Command
			if class == ClassSend {
				what += " --attendee"
			}
			if err := a.checkRisk(cmd, what, class, spec.LeavesMailbox, a.currentAccount(cmd)); err != nil {
				return err
			}
			loc := a.location()
			sp, err := a.eventTimes(timeInput{start: flagString(cmd, "start"), end: flagString(cmd, "end"),
				duration: flagString(cmd, "duration"), allDay: flagBool(cmd, "all-day")}, nil, a.clock(), loc)
			if err != nil {
				return err
			}
			body, bodySet, err := a.readBody(cmd)
			if err != nil {
				return err
			}
			s, _, err := a.openCalendar(cmd, "")
			if err != nil {
				return err
			}
			base, err := s.calendarBase(cmd)
			if err != nil {
				return err
			}
			ev := map[string]any{
				"subject":  title,
				"start":    toGraphTime(sp.start, loc.String()),
				"end":      toGraphTime(sp.end, loc.String()),
				"isAllDay": sp.allDay,
			}
			if l := strings.TrimSpace(flagString(cmd, "location")); l != "" {
				ev["location"] = map[string]string{"displayName": l}
			}
			if bodySet {
				ev["body"] = (&compose{body: body, html: flagBool(cmd, "html")}).bodyJSON()
			}
			if len(att) > 0 {
				list := []map[string]any{}
				for _, g := range att {
					list = append(list, attendeeJSON(g.EmailAddress.Name, g.EmailAddress.Address, "required"))
				}
				ev["attendees"] = list
			}
			if flagBool(cmd, "online") {
				ev["isOnlineMeeting"] = true
				ev["onlineMeetingProvider"] = "teamsForBusiness"
			}
			resp, err := s.do(http.MethodPost, base+"/events", nil, ev)
			if err != nil {
				return a.eventErr(err)
			}
			var created graphEvent
			if err := s.decode(resp, "POST event", &created); err != nil {
				return err
			}
			if !validID(created.ID) {
				return api.New(api.KindServer, a.t("event.bad_id"))
			}
			ref, err := s.ref(created.ID)
			if err != nil {
				return err
			}
			// Read the event back, so the output shows what the server
			// stored, not what was asked for.
			back, err := s.getEvent(created.ID)
			if err != nil {
				var e *api.Error
				if errors.As(err, &e) {
					return &api.Error{Kind: e.Kind, Status: e.Status, Details: e.Details,
						Message: a.t("event.readback_failed", ref, e.Message)}
				}
				return err
			}
			return s.reportEvent(cmd, s.eventView(ref, back), "created")
		},
	}
	cmd.Flags().String("start", "", "start: \"tuesday 14:00\", 2026-12-01T09:00, or a day with --all-day")
	cmd.Flags().String("end", "", "end: 15:00, \"wednesday 10:00\", or the last day with --all-day")
	cmd.Flags().String("duration", "", "length instead of --end: 1h, 90m, 1h30m, 1:30")
	cmd.Flags().Bool("all-day", false, "an all-day event; --start and --end are days")
	cmd.Flags().String("location", "", "where")
	cmd.Flags().StringArray("attendee", nil, "invite someone: \"Name <addr>\" or addr (repeatable; class send)")
	cmd.Flags().Bool("online", false, "add a Teams meeting")
	addBodyFlags(cmd)
	addCalendarFlags(cmd)
	return cmd
}

func (a *app) eventUpdateCommand() *cobra.Command {
	changeFlags := []string{"title", "start", "end", "duration", "location", "body", "body-file", "add-attendee", "remove-attendee"}
	cmd := &cobra.Command{
		Use:   "update <ref>",
		Short: lookupSpec("event update").Summary,
		Long: "Change an event. A new --start keeps the event's length unless --end or --duration\n" +
			"is given; a bare time at --end belongs to the start's day. The change is sent with\n" +
			"the event's etag (If-Match): if someone changed the event in between, the answer is\n" +
			"kind conflict and nothing changed. --etag uses the etag from an earlier listing\n" +
			"instead of the current one.\n\n" +
			"Class write, but send when the event has attendees or --add-attendee or\n" +
			"--remove-attendee is given, because Exchange notifies them; that needs --force and\n" +
			"policy.send. A ref from a listing is one occurrence of a series and only that\n" +
			"occurrence changes; --series changes the whole series.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("event update")
			changed := false
			for _, f := range changeFlags {
				changed = changed || cmd.Flags().Changed(f)
			}
			if !changed {
				return api.New(api.KindUsage, a.t("event.nothing_to_change"))
			}
			add, err := a.recipients(cmd, "add-attendee")
			if err != nil {
				return err
			}
			rem, err := a.recipients(cmd, "remove-attendee")
			if err != nil {
				return err
			}
			attChange := len(add)+len(rem) > 0
			pre, what := spec.Class, spec.Command
			if attChange {
				pre, what = ClassSend, spec.Command+" --add-attendee/--remove-attendee"
			}
			acct := a.currentAccount(cmd)
			if err := a.checkRisk(cmd, what, pre, spec.LeavesMailbox, acct); err != nil {
				return err
			}
			if cmd.Flags().Changed("title") && strings.TrimSpace(flagString(cmd, "title")) == "" {
				return api.New(api.KindUsage, a.t("event.need_title"))
			}
			body, bodySet, err := a.readBody(cmd)
			if err != nil {
				return err
			}
			s, id, err := a.openCalendar(cmd, args[0])
			if err != nil {
				return err
			}
			ev, err := s.getEvent(id)
			if err != nil {
				return err
			}
			if ev, err = s.seriesTarget(ev, flagBool(cmd, "series")); err != nil {
				return err
			}
			patch := map[string]any{}
			if cmd.Flags().Changed("title") {
				patch["subject"] = strings.TrimSpace(flagString(cmd, "title"))
			}
			if cmd.Flags().Changed("location") {
				patch["location"] = map[string]string{"displayName": strings.TrimSpace(flagString(cmd, "location"))}
			}
			if bodySet {
				patch["body"] = (&compose{body: body, html: flagBool(cmd, "html")}).bodyJSON()
			}
			in := timeInput{start: flagString(cmd, "start"), end: flagString(cmd, "end"), duration: flagString(cmd, "duration")}
			if in.start != "" || in.end != "" || in.duration != "" {
				cur, ok := a.eventSpan(ev)
				if !ok {
					return api.New(api.KindServer, a.t("event.bad_times"))
				}
				loc := a.location()
				sp, err := a.eventTimes(in, &cur, a.clock(), loc)
				if err != nil {
					return err
				}
				patch["start"] = toGraphTime(sp.start, loc.String())
				patch["end"] = toGraphTime(sp.end, loc.String())
			}
			if attChange {
				list, err := a.changeAttendees(ev.Attendees, add, rem)
				if err != nil {
					return err
				}
				patch["attendees"] = list
			}
			// The class follows what is on the event: decided now, after
			// reading it and before changing anything.
			if class := updateClass(s.facts(ev), attChange); class != pre {
				if err := a.checkRisk(cmd, a.t("event.what_attendees", spec.Command), class, spec.LeavesMailbox, acct); err != nil {
					return err
				}
			}
			etag := ev.ETag
			if cmd.Flags().Changed("etag") {
				etag = flagString(cmd, "etag")
			}
			// Never a blind overwrite: without an etag nothing is sent.
			if etag == "" {
				return api.New(api.KindServer, a.t("event.no_etag"))
			}
			h := http.Header{"If-Match": {etag}}
			resp, err := s.doHeaders(http.MethodPatch, eventPath(ev.ID), nil, patch, h)
			if err != nil {
				return a.eventErr(err)
			}
			var updated graphEvent
			if err := s.decode(resp, "PATCH event", &updated); err != nil {
				return err
			}
			if !validID(updated.ID) {
				updated.ID = ev.ID
			}
			ref, err := s.ref(updated.ID)
			if err != nil {
				return err
			}
			return s.reportEvent(cmd, s.eventView(ref, updated), "updated")
		},
	}
	cmd.Flags().String("title", "", "new title")
	cmd.Flags().String("start", "", "new start (keeps the length)")
	cmd.Flags().String("end", "", "new end")
	cmd.Flags().String("duration", "", "new length: 1h, 90m, 1h30m, 1:30")
	cmd.Flags().String("location", "", "new location")
	cmd.Flags().StringArray("add-attendee", nil, "invite someone (repeatable; class send)")
	cmd.Flags().StringArray("remove-attendee", nil, "uninvite someone by address (repeatable; class send)")
	cmd.Flags().Bool("series", false, "change the whole series, not one occurrence")
	cmd.Flags().String("etag", "", "change only if the event still has this etag (from --json)")
	addBodyFlags(cmd)
	cmd.Flags().String("mailbox", "", "shared mailbox: an alias from account.<name>.mailboxes, or its address")
	return cmd
}

// changeAttendees removes and adds attendees; everyone else keeps their
// type. Removing someone who is not on the event is a usage error (without
// the address: the list comes from the calendar).
func (a *app) changeAttendees(cur []graphAttendee, add, rem []graphAddress) ([]map[string]any, error) {
	drop := map[string]bool{}
	for _, r := range rem {
		drop[strings.ToLower(r.EmailAddress.Address)] = true
	}
	list := []map[string]any{}
	seen := map[string]bool{}
	for _, at := range cur {
		addr := strings.ToLower(at.EmailAddress.Address)
		if drop[addr] {
			delete(drop, addr)
			continue
		}
		seen[addr] = true
		list = append(list, attendeeJSON(at.EmailAddress.Name, at.EmailAddress.Address, at.Type))
	}
	if len(drop) > 0 {
		return nil, api.New(api.KindUsage, a.t("event.not_attendee", len(drop)))
	}
	for _, g := range add {
		addr := strings.ToLower(g.EmailAddress.Address)
		if seen[addr] {
			continue
		}
		seen[addr] = true
		list = append(list, attendeeJSON(g.EmailAddress.Name, g.EmailAddress.Address, "required"))
	}
	return list, nil
}

func (a *app) eventDeleteCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "delete <ref>",
		Short: lookupSpec("event delete").Summary,
		Long: "Delete an event: class delete, needs --force. When you organize it and it has\n" +
			"attendees, Exchange sends them a cancellation; when it is an invitation from someone\n" +
			"else, deleting it declines. Both are class send and need policy.send as well.\n" +
			"A ref from a listing is one occurrence; --series deletes the whole series.\n\n" +
			"Microsoft does not protect deletes with the etag. The CLI reads the event again right\n" +
			"before deleting and stops with kind conflict if it changed since it was read (or\n" +
			"since the listing, with --etag). This is best effort: a change in the last moment\n" +
			"before the delete is not caught.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("event delete")
			acct := a.currentAccount(cmd)
			if err := a.checkRisk(cmd, spec.Command, spec.Class, spec.LeavesMailbox, acct); err != nil {
				return err
			}
			s, id, err := a.openCalendar(cmd, args[0])
			if err != nil {
				return err
			}
			ev, err := s.getEvent(id)
			if err != nil {
				return err
			}
			if ev, err = s.seriesTarget(ev, flagBool(cmd, "series")); err != nil {
				return err
			}
			class := deleteClass(s.facts(ev))
			if class == ClassSend {
				if err := a.checkRisk(cmd, a.t("event.what_notifies", spec.Command), class, spec.LeavesMailbox, acct); err != nil {
					return err
				}
			}
			// Graph ignores If-Match on DELETE (measured), so the CLI reads
			// the event once more right before deleting it: a change since
			// the listing (--etag) or since the class decision stops here.
			// A change in the last moment is not caught.
			want := ev.ETag
			if cmd.Flags().Changed("etag") {
				want = flagString(cmd, "etag")
			}
			fresh, err := s.getEventSelect(ev.ID, deleteCheckSelect)
			if err != nil {
				return err
			}
			if fc := deleteClass(s.facts(fresh)); fc == ClassSend && class != ClassSend {
				class = fc
				if err := a.checkRisk(cmd, a.t("event.what_notifies", spec.Command), class, spec.LeavesMailbox, acct); err != nil {
					return err
				}
			}
			if fresh.ETag == "" || fresh.ETag != want {
				return api.New(api.KindConflict, a.t("event.conflict"))
			}
			h := http.Header{"If-Match": {fresh.ETag}}
			if _, err := s.doHeaders(http.MethodDelete, eventPath(ev.ID), nil, nil, h); err != nil {
				return a.eventErr(err)
			}
			ref, err := s.ref(ev.ID)
			if err != nil {
				return err
			}
			notified := class == ClassSend
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Ref      string `json:"ref"`
					ID       string `json:"id"`
					Action   string `json:"action"`
					Notified bool   `json:"notified"`
				}{ref, ev.ID, "deleted", notified})
			}
			a.println("%s", a.t("event.deleted", ref))
			if notified {
				a.println("%s", a.t("event.deleted_notified"))
			}
			return nil
		},
	}
	cmd.Flags().Bool("series", false, "delete the whole series, not one occurrence")
	cmd.Flags().String("etag", "", "delete only if the event still has this etag (from --json)")
	cmd.Flags().String("mailbox", "", "shared mailbox: an alias from account.<name>.mailboxes, or its address")
	return cmd
}

// respondActions maps the CLI's answers to Graph's actions.
var respondActions = map[string]string{"accept": "accept", "decline": "decline", "tentative": "tentativelyAccept"}

func (a *app) eventRespondCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "respond <ref> accept|decline|tentative",
		Short: lookupSpec("event respond").Summary,
		Long: "Answer an invitation. The answer goes to the organizer: class send, needs --force and\n" +
			"policy.send. With --no-notify only your calendar changes and nothing is sent (class\n" +
			"write); --comment then has no one to reach and is refused.\n\n" +
			"decline removes the event from your calendar (Outlook moves it to Deleted Items); with\n" +
			"--no-notify the organizer is not told.",
		Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			spec := lookupSpec("event respond")
			answer := strings.ToLower(args[1])
			action, ok := respondActions[answer]
			if !ok {
				return api.New(api.KindUsage, a.t("event.bad_answer", args[1]))
			}
			notify := !flagBool(cmd, "no-notify")
			if !notify && cmd.Flags().Changed("comment") {
				return api.New(api.KindUsage, a.t("event.comment_no_notify"))
			}
			class, what := respondClass(notify), spec.Command
			if !notify {
				what += " --no-notify"
			}
			if err := a.checkRisk(cmd, what, class, spec.LeavesMailbox, a.currentAccount(cmd)); err != nil {
				return err
			}
			s, id, err := a.openCalendar(cmd, args[0])
			if err != nil {
				return err
			}
			body := map[string]any{"sendResponse": notify}
			if c := flagString(cmd, "comment"); c != "" {
				body["comment"] = c
			}
			if _, err := s.do(http.MethodPost, eventPath(id)+"/"+action, nil, body); err != nil {
				return a.eventErr(err)
			}
			ref, err := s.ref(id)
			if err != nil {
				return err
			}
			if wantJSON(cmd) {
				return a.printJSON(struct {
					Ref          string `json:"ref"`
					ID           string `json:"id"`
					Action       string `json:"action"`
					ResponseSent bool   `json:"response_sent"`
				}{ref, id, answer, notify})
			}
			msg := a.t("event.answered_"+answer, ref)
			if notify {
				a.println("%s; %s", msg, a.t("event.answer_sent"))
			} else {
				a.println("%s; %s", msg, a.t("event.answer_not_sent"))
			}
			return nil
		},
	}
	cmd.Flags().String("comment", "", "a note for the organizer (not with --no-notify)")
	cmd.Flags().Bool("no-notify", false, "do not send the answer to the organizer (class write)")
	cmd.Flags().String("mailbox", "", "shared mailbox: an alias from account.<name>.mailboxes, or its address")
	return cmd
}
