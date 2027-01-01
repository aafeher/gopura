package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/aafeher/gopura/internal/store"
)

// Log shows what has happened.
type Log struct {
	store *store.Store
	// zone says when a day begins and ends.
	zone *time.Location
}

// NewLog returns the log in the database. The zone is the one of the organization.
func NewLog(db *store.Store, zone *time.Location) *Log { return &Log{store: db, zone: zone} }

// LogEntry is exported because its name becomes the name of the type in the client.
type LogEntry struct {
	ID          string      `json:"id" doc:"Its number. A later entry has a higher one."`
	At          time.Time   `json:"at"`
	Action      string      `json:"action" enum:"access.confirmed,access.drift_corrected,access.drift_found,access.drift_gone,access.ended,access.given,access.granted,access.taken,application.added,application.changed,application.reinstated,application.retired,application.review_begun,application.review_closed,application.secret_renewed,application.secret_shown,person.changed,person.deputy_chosen,person.deputy_ended,person.invited,person.invited_again,person.last_day_changed,person.left,person.manager_changed,person.returned,portal_role.ended,portal_role.granted,request.added,request.approved,request.cancelled,request.passed_on,request.rejected,request.step_approved,role.added,role.changed,role.exclusion_added,role.exclusion_ended"`
	Actor       *PersonName `json:"actor,omitempty" doc:"Who did it. Missing if it was the portal itself."`
	Person      *PersonName `json:"person,omitempty" doc:"Whom it is about"`
	Application *Named      `json:"application,omitempty"`
	Role        *Named      `json:"role,omitempty"`
}

// LogPage is exported for the same reason.
type LogPage struct {
	Entries []LogEntry `json:"entries" nullable:"false" doc:"Newest first"`
	Next    string     `json:"next,omitempty" doc:"The cursor of the next page. Missing on the last one."`
}

// LogChange is exported for the same reason.
type LogChange struct {
	Field  string   `json:"field" enum:"approver,approverKind,connection,deputy,difference,fields,firstDay,key,lastDay,manager,maxDays,otherRole,owner,pkce,portalRole,reason,redirectUris,requestable,reviewMonths,signatureAlgorithm,status,step,url"`
	Before []string `json:"before,omitzero" nullable:"false" doc:"Missing if nothing was noted about before, and empty if there was no value. People appear by their name, and a role by its key after the one of its application."`
	After  []string `json:"after,omitzero" nullable:"false" doc:"The same for afterwards"`
}

// LogEntryDetails is exported for the same reason.
type LogEntryDetails struct {
	LogEntry
	InPlaceOf *PersonName `json:"inPlaceOf,omitempty" doc:"Who should have decided, if somebody else did"`
	Changes   []LogChange `json:"changes" nullable:"false"`
	Position  *int64      `json:"position,omitempty" doc:"The place in the chain. Missing if somebody has added the entry in the database."`
	Hash      string      `json:"hash,omitempty"`
}

type (
	logInput struct {
		Search string `query:"search" maxLength:"255" doc:"Words that all have to be in the names of the people, the application or the role"`
		Kind   string `query:"kind" enum:"access,application,person,portal_role,request,role" doc:"The first part of the action"`
		Since  string `query:"since" format:"date" doc:"The first day, as the organization counts it"`
		Until  string `query:"until" format:"date" doc:"The last day"`
		Cursor string `query:"cursor" pattern:"^[1-9][0-9]{0,17}$"`
		Limit  int32  `query:"limit" minimum:"1" maximum:"100" default:"50"`
	}
	logOutput     struct{ Body LogPage }
	logEntryInput struct {
		ID string `path:"id" pattern:"^[1-9][0-9]{0,17}$"`
	}
	logEntryOutput struct{ Body LogEntryDetails }
)

func (s *server) registerLog() {
	register(s, operation{
		id: "list-log-entries", method: http.MethodGet, path: "/log-entries", summary: "What has happened, newest first",
		permission: permissionAdministrator,
	}, func(ctx context.Context, input *logInput) (*logOutput, error) { return s.log.list(ctx, input) })
	register(s, operation{
		id: "get-log-entry", method: http.MethodGet, path: "/log-entries/{id}", summary: "One entry with everything that was noted",
		permission: permissionAdministrator, errors: []int{http.StatusNotFound},
	}, func(ctx context.Context, input *logEntryInput) (*logEntryOutput, error) {
		return s.log.get(ctx, input.ID)
	})
}

// dayStart returns the moment at which a day begins, or nil without a day.
func (l *Log) dayStart(day string, later int) (*time.Time, error) {
	if day == "" {
		return nil, nil //nolint:nilnil // Without a day there is no limit.
	}
	date, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, err
	}
	date = date.AddDate(0, 0, later)
	start := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, l.zone)
	if start.Day() != date.Day() {
		// In some zones the clock is put forward at midnight. The day then begins at that moment.
		_, start = start.ZoneBounds()
	}
	return &start, nil
}

func (l *Log) list(ctx context.Context, input *logInput) (*logOutput, error) {
	if !isText(input.Search) {
		return nil, invalid("query.search")
	}
	search := store.LogSearch{Text: input.Search, Kind: input.Kind}
	var err error
	if search.Since, err = l.dayStart(input.Since, 0); err != nil {
		return nil, invalid("query.since")
	}
	if search.Until, err = l.dayStart(input.Until, 1); err != nil {
		return nil, invalid("query.until")
	}
	if input.Cursor != "" {
		before, err := strconv.ParseInt(input.Cursor, 10, 64)
		if err != nil {
			return nil, invalid("query.cursor")
		}
		search.Before = &before
	}
	entries, more, err := l.store.LogEntries(ctx, search, input.Limit)
	if err != nil {
		return nil, err
	}
	page := LogPage{Entries: make([]LogEntry, len(entries))}
	for i, entry := range entries {
		page.Entries[i] = logEntryOf(entry)
	}
	if more {
		page.Next = page.Entries[len(entries)-1].ID
	}
	return &logOutput{Body: page}, nil
}

func (l *Log) get(ctx context.Context, id string) (*logEntryOutput, error) {
	sequence, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return nil, fail(codeNotFound)
	}
	entry, err := l.store.LogEntry(ctx, sequence)
	if errors.Is(err, store.ErrNoLogEntry) {
		return nil, fail(codeNotFound)
	}
	if err != nil {
		return nil, err
	}
	details := LogEntryDetails{
		LogEntry: logEntryOf(entry), InPlaceOf: nameOf(entry.InPlaceOf), Position: entry.Position, Hash: hex.EncodeToString(entry.Hash),
	}
	if details.Changes, err = changesOf(entry.Before, entry.After); err != nil {
		return nil, err
	}
	if err := l.nameRoles(ctx, details.Changes); err != nil {
		return nil, err
	}
	return &logEntryOutput{Body: details}, l.namePeople(ctx, details.Changes)
}

func logEntryOf(entry store.LogEntry) LogEntry {
	named := func(id *string, name store.Texts) *Named {
		if id == nil {
			return nil
		}
		return &Named{ID: *id, Name: Texts(name)}
	}
	return LogEntry{
		ID: strconv.FormatInt(entry.Sequence, 10), At: entry.At, Action: entry.Action, Actor: nameOf(entry.Actor), Person: nameOf(entry.Person),
		Application: named(entry.ApplicationID, entry.ApplicationName), Role: named(entry.RoleID, entry.RoleName),
	}
}

// Under these names the fields of the log appear in the API. Those without a name are elsewhere in the answer.
var logFields = map[string]string{
	"approver_id": "approver", "approver_kind": "approverKind", "connection": "connection", "deputy_id": "deputy", "difference": "difference", "due_on": "lastDay", "ends_on": "lastDay", "fields": "fields", "key": "key", "manager_id": "manager", "max_days": "maxDays",
	"other_role_id": "otherRole", "owner_id": "owner", "pkce": "pkce", "reason": "reason", "redirect_uris": "redirectUris", "requestable": "requestable", "review_months": "reviewMonths", "role": "portalRole",
	"signature_algorithm": "signatureAlgorithm", "status": "status", "step": "step", "url": "url", "valid_from": "firstDay", "valid_until": "lastDay",
	"application_id": "", "in_place_of": "", "person_id": "", "request_id": "", "review_id": "", "role_id": "", "subject_id": "",
}

// changesOf puts what was noted before and afterwards side by side.
func changesOf(before, after []byte) ([]LogChange, error) {
	var sides [2]map[string]any
	for i, side := range [][]byte{before, after} {
		if side == nil {
			continue
		}
		if err := json.Unmarshal(side, &sides[i]); err != nil {
			return nil, fmt.Errorf("read an entry of the log: %w", err)
		}
	}
	changes := []LogChange{}
	for name, field := range logFields {
		old, was := sides[0][name]
		value, is := sides[1][name]
		if field != "" && (was || is) {
			change := LogChange{Field: field}
			if was {
				change.Before = textsOf(old)
			}
			if is {
				change.After = textsOf(value)
			}
			changes = append(changes, change)
		}
	}
	slices.SortFunc(changes, func(a, b LogChange) int { return strings.Compare(a.Field, b.Field) })
	return changes, nil
}

func textsOf(value any) []string {
	switch value := value.(type) {
	case nil:
		return []string{}
	case []any:
		texts := []string{}
		for _, one := range value {
			texts = append(texts, textsOf(one)...)
		}
		return texts
	default:
		return []string{fmt.Sprint(value)}
	}
}

// namePeople replaces the IDs of people by their names.
func (l *Log) namePeople(ctx context.Context, changes []LogChange) error {
	var ids []string
	each := func(do func(value *string)) {
		for _, change := range changes {
			if !slices.Contains([]string{"approver", "deputy", "manager", "owner"}, change.Field) {
				continue
			}
			for _, side := range [][]string{change.Before, change.After} {
				for i := range side {
					do(&side[i])
				}
			}
		}
	}
	each(func(value *string) {
		if _, err := uuid.Parse(*value); err == nil {
			ids = append(ids, *value)
		}
	})
	if len(ids) == 0 {
		return nil
	}
	people, err := l.store.PeopleNames(ctx, ids)
	if err != nil {
		return err
	}
	each(func(value *string) {
		if at := slices.IndexFunc(people, func(person store.PersonName) bool { return person.ID == *value }); at >= 0 {
			*value = people[at].DisplayName
		}
	})
	return nil
}

// nameRoles replaces the IDs of roles by their keys, which are the same in every language.
func (l *Log) nameRoles(ctx context.Context, changes []LogChange) error {
	for _, change := range changes {
		if change.Field != "otherRole" {
			continue
		}
		for _, side := range [][]string{change.Before, change.After} {
			keys, err := l.store.RoleKeys(ctx, side)
			if err != nil {
				return err
			}
			for i, id := range side {
				if key, ok := keys[id]; ok {
					side[i] = key
				}
			}
		}
	}
	return nil
}
