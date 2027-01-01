package jobs

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/rivertype"

	"github.com/aafeher/gopura/internal/access"
	"github.com/aafeher/gopura/internal/mail"
	"github.com/aafeher/gopura/internal/store"
)

// fakeMail keeps the messages, and fails as often as it is told to. The installation speaks English.
type fakeMail struct {
	mu       sync.Mutex
	failures []error
	messages []mail.Message
}

func (f *fakeMail) Send(ctx context.Context, message mail.Message) error {
	if _, ok := ctx.Deadline(); !ok {
		return errors.New("it could take forever")
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.failures) > 0 {
		err := f.failures[0]
		f.failures = f.failures[1:]
		return err
	}
	f.messages = append(f.messages, message)
	return nil
}

func (*fakeMail) Language(chosen string) string { return cmp.Or(chosen, "en") }

func (f *fakeMail) sent() []mail.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.messages
}

type fakeNotices struct {
	notice store.Notice
	needed bool
}

func (f fakeNotices) Notice(context.Context, store.NoticeJob, time.Time) (store.Notice, bool, error) {
	return f.notice, f.needed, nil
}

func tell(t *testing.T, notices fakeNotices, job store.NoticeJob, sender *fakeMail, attempt int) (string, error) {
	t.Helper()
	var log bytes.Buffer
	w := &noticeWorker{logger: slog.New(slog.NewTextHandler(&log, nil)), notices: notices, mail: sender, zone: time.UTC}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	err := w.Work(ctx, &river.Job[store.NoticeJob]{JobRow: &rivertype.JobRow{Attempt: attempt, MaxAttempts: 84}, Args: job})
	return log.String(), err
}

func TestNoMessageThatIsNoLongerNeeded(t *testing.T) {
	sender := &fakeMail{}
	if _, err := tell(t, fakeNotices{}, store.NoticeJob{Notice: store.NoticeRequested}, sender, 1); err != nil || len(sender.sent()) != 0 {
		t.Errorf("sent %+v, %v", sender.sent(), err)
	}
}

func TestWhatAMessageSays(t *testing.T) {
	request := store.AccessRequest{
		Request: access.Request{RequesterID: "anna", SubjectID: "anna"}, ID: "7", Reason: "secret reason", Decisions: []store.StepDecision{{Comment: "secret comment"}},
		Subject: store.PersonName{DisplayName: "Anna"}, RoleName: store.Texts{"en": "Reader", "hu": "Olvasó"}, ApplicationName: store.Texts{"en": "Wiki"},
		LastDay: time.Date(2027, 6, 8, 0, 0, 0, 0, time.UTC),
	}
	for _, test := range []struct{ notice, status, text, path, instead string }{
		{store.NoticeRequested, store.RequestPending, "requested", "/approvals/7", ""},
		{store.NoticeRequested, store.RequestPending, "deputy", "/approvals/7", "Max Boss"},
		{store.NoticeReminder, store.RequestPending, "reminder", "/approvals/7", ""},
		{store.NoticePassedOn, store.RequestPending, "passed_on", "/approvals/7", ""},
		{store.NoticeDecided, store.RequestApproved, "approved", "/access", ""},
		{store.NoticeDecided, store.RequestRejected, "rejected", "/access", ""},
	} {
		request.Status = test.status
		sender := &fakeMail{failures: []error{errors.New("server is down")}}
		notices := fakeNotices{store.Notice{Email: "jane@example.org", Language: "hu", Request: request}, true}
		if test.instead != "" {
			notices.notice.For = &store.PersonName{DisplayName: test.instead}
		}
		job := store.NoticeJob{Notice: test.notice, RequestID: "7", PersonID: "jane"}
		if log, err := tell(t, notices, job, sender, 84); err == nil || !strings.Contains(log, "server is down") || !strings.Contains(log, "given up") || strings.Contains(log, "example.org") || strings.Contains(log, "Anna") {
			t.Errorf("%s: error %v, log %s", test.text, err, log)
		}
		if _, err := tell(t, notices, job, sender, 1); err != nil || len(sender.sent()) != 1 {
			t.Fatalf("%s: sent %+v, %v", test.text, sender.sent(), err)
		}
		got := sender.sent()[0]
		if got.To != "jane@example.org" || got.Text != test.text || got.Path != test.path || got.Language != "hu" || got.ID != test.notice+".7.jane" ||
			got.Values["role"] != "Olvasó" || got.Values["application"] != "Wiki" || got.Values["person"] != "Anna" || got.Values["date"] != "2027-06-08" ||
			got.Values["instead"] != test.instead {
			t.Errorf("message = %+v", got)
		}
		for name, value := range got.Values {
			if strings.Contains(value, "secret") {
				t.Errorf("%s: %s contains what is personal", test.text, name)
			}
		}
	}
}

func TestWhoeverDecidesTwiceGetsTwoMessages(t *testing.T) {
	sender := &fakeMail{}
	notices := fakeNotices{store.Notice{Email: "jane@example.org", Request: store.AccessRequest{ID: "7", Status: store.RequestPending}}, true}
	for _, step := range []int32{1, 2} {
		job := store.NoticeJob{Notice: store.NoticeRequested, RequestID: "7", PersonID: "jane", Step: step}
		if _, err := tell(t, notices, job, sender, 1); err != nil {
			t.Fatal(err)
		}
	}
	if sent := sender.sent(); len(sent) != 2 || sent[0].ID != "requested.7.jane" || sent[1].ID != "requested.7.jane.2" {
		t.Errorf("sent %+v", sent)
	}
}

func TestANameInAnotherLanguageIsBetterThanNone(t *testing.T) {
	// The default language was another one when the names were entered.
	request := store.AccessRequest{ID: "7", Status: store.RequestPending, RoleName: store.Texts{"fr": "Lecteur", "de": "Leser"}, ApplicationName: store.Texts{"fr": "Wiki"}}
	sender := &fakeMail{}
	notices := fakeNotices{store.Notice{Email: "jane@example.org", Language: "hu", Request: request}, true}
	if _, err := tell(t, notices, store.NoticeJob{Notice: store.NoticeRequested, RequestID: "7", PersonID: "jane"}, sender, 1); err != nil || len(sender.sent()) != 1 {
		t.Fatalf("sent %+v, %v", sender.sent(), err)
	}
	if got := sender.sent()[0].Values; got["application"] != "Wiki" || got["role"] != "Leser" {
		t.Errorf("values = %+v", got)
	}
}

func TestAMessageIsTriedForAboutThreeDays(t *testing.T) {
	w := &noticeWorker{}
	total := time.Duration(0)
	for attempt := 1; attempt < (store.NoticeJob{}).InsertOpts().MaxAttempts; attempt++ {
		next := w.NextRetry(&river.Job[store.NoticeJob]{JobRow: &rivertype.JobRow{Attempt: attempt}})
		total += time.Until(next).Round(time.Second)
	}
	if total < 70*time.Hour || total > 76*time.Hour {
		t.Errorf("it is tried for %s", total)
	}
}
