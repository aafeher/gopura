package mail

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net"
	"net/http/httptest"
	netmail "net/mail"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aafeher/gopura/internal/config"
)

// server is a mail server that keeps what it gets.
type server struct {
	port  int
	roots *x509.CertPool

	mu       sync.Mutex
	messages []string
	logins   []string
	// after is how the server behaves once it has accepted a message.
	after string
}

// listen starts a server. With "none" it offers no encryption at all.
func listen(t *testing.T, encryption string) *server {
	t.Helper()
	// Its certificate is for 127.0.0.1.
	web := httptest.NewUnstartedServer(nil)
	web.StartTLS()
	web.Close()
	roots := x509.NewCertPool()
	roots.AddCert(web.Certificate())
	secure := &tls.Config{Certificates: web.TLS.Certificates, MinVersion: tls.VersionTLS12}

	listener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It listens as long as the test runs.
	if err != nil {
		t.Fatal(err)
	}
	s := &server{port: listener.Addr().(*net.TCPAddr).Port, roots: roots}
	var open sync.WaitGroup
	t.Cleanup(func() {
		_ = listener.Close()
		open.Wait()
	})
	open.Go(func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			open.Go(func() {
				_ = connection.SetDeadline(time.Now().Add(20 * time.Second))
				if encryption == config.MailTLS {
					connection = tls.Server(connection, secure)
				}
				s.talk(connection, encryption, secure)
				_ = connection.Close()
			})
		}
	})
	return s
}

func (s *server) talk(connection net.Conn, encryption string, secure *tls.Config) {
	encrypted := encryption == config.MailTLS
	lines := bufio.NewReader(connection)
	say := func(text string) { _, _ = io.WriteString(connection, text+"\r\n") }
	say("220 ready")
	for {
		line, err := lines.ReadString('\n')
		if err != nil {
			return
		}
		switch command, rest, _ := strings.Cut(strings.TrimSpace(line), " "); strings.ToUpper(command) {
		case "EHLO":
			say("250-hello")
			if encryption == config.MailStartTLS && !encrypted {
				say("250-STARTTLS")
			}
			if encrypted {
				say("250-AUTH CRAM-MD5 NTLM LOGIN PLAIN")
			}
			say("250 8BITMIME")
		case "STARTTLS":
			say("220 go on")
			connection = tls.Server(connection, secure)
			lines, encrypted = bufio.NewReader(connection), true
		case "AUTH":
			words := strings.Fields(rest)
			login, _ := base64.StdEncoding.DecodeString(words[len(words)-1])
			s.mu.Lock()
			s.logins = append(s.logins, strings.ReplaceAll(string(login), "\x00", " "))
			s.mu.Unlock()
			say("235 welcome")
		case "RCPT":
			if strings.Contains(rest, "nobody") {
				say("550 " + strings.ToUpper(rest) + ", so the user nobody is unknown here")
				continue
			}
			say("250 fine")
		case "DATA":
			say("354 go on")
			var text strings.Builder
			for {
				line, err := lines.ReadString('\n')
				if err != nil {
					return
				}
				if line == ".\r\n" {
					break
				}
				text.WriteString(strings.TrimPrefix(line, "."))
			}
			s.mu.Lock()
			s.messages = append(s.messages, text.String())
			s.mu.Unlock()
			say("250 kept")
			if s.after == "closes" {
				return
			}
		case "RSET":
			if s.after == "busy" {
				say("421 too much to do")
				return
			}
			say("250 fine")
		case "QUIT":
			if s.after == "drops" {
				return
			}
			say("221 bye")
			return
		default:
			say("250 fine")
		}
	}
}

func (s *server) kept() (messages, logins []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.messages, s.logins
}

func (s *server) sender(t *testing.T, settings config.Mail) *Sender {
	t.Helper()
	settings.Host, settings.Port, settings.From = "127.0.0.1", s.port, "gopura@example.org"
	sender, err := New(settings, "https://gopura.example.org", "en")
	if err != nil {
		t.Fatal(err)
	}
	sender.roots = s.roots
	return sender
}

var request = Message{
	ID: "requested.1.2", To: "jane@example.org", Text: "requested", Path: "/approvals/1",
	Values: map[string]string{"instead": "Jane Doe", "person": "Anna Kovács-Szentgyörgyi", "application": "Wiki", "role": "Reader", "date": "2027-06-08", "count": "2"},
}

func TestNothingIsSentWithoutTheEncryptionThatWasAskedFor(t *testing.T) {
	plain := listen(t, config.MailNone)
	if err := plain.sender(t, config.Mail{Encryption: config.MailStartTLS}).Send(t.Context(), request); err == nil {
		t.Error("sent without encryption")
	}
	for _, encryption := range []string{config.MailStartTLS, config.MailTLS} {
		s := listen(t, encryption)
		sender := s.sender(t, config.Mail{Encryption: encryption})
		sender.roots = x509.NewCertPool()
		if err := sender.Send(t.Context(), request); err == nil {
			t.Errorf("%s: sent to a server with an unknown certificate", encryption)
		}
		if messages, _ := s.kept(); len(messages) != 0 {
			t.Errorf("%s: messages = %q", encryption, messages)
		}
	}
	if messages, _ := plain.kept(); len(messages) != 0 {
		t.Errorf("messages = %q", messages)
	}
}

func TestEveryMessageUsesTheNewestPassword(t *testing.T) {
	file := filepath.Join(t.TempDir(), "password")
	for _, encryption := range []string{config.MailStartTLS, config.MailTLS} {
		s := listen(t, encryption)
		sender := s.sender(t, config.Mail{Encryption: encryption, User: "me", PasswordFile: file})
		for _, password := range []string{"hunter1", "hunter2"} {
			if err := os.WriteFile(file, []byte(password+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := sender.Send(t.Context(), request); err != nil {
				t.Fatalf("%s: %v", encryption, err)
			}
		}
		messages, logins := s.kept()
		if len(messages) != 2 || len(logins) != 2 || logins[0] != " me hunter1" || logins[1] != " me hunter2" {
			t.Errorf("%s: %d messages, logins %q", encryption, len(messages), logins)
		}
	}
}

func TestACheckSignsInAndSendsNothing(t *testing.T) {
	password := filepath.Join(t.TempDir(), "password")
	if err := os.WriteFile(password, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := listen(t, config.MailStartTLS)
	if err := s.sender(t, config.Mail{Encryption: config.MailStartTLS, User: "gopura", PasswordFile: password}).Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.messages) != 0 || len(s.logins) != 1 {
		t.Errorf("messages = %d, logins = %d, want none and one", len(s.messages), len(s.logins))
	}
	if listen(t, config.MailNone).sender(t, config.Mail{Encryption: config.MailStartTLS}).Check(t.Context()) == nil {
		t.Error("a server without the encryption that was asked for passes")
	}
}

func TestACheckDoesNotWaitForAServerThatIsSilent(t *testing.T) {
	// It accepts connections and never says a word.
	listener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It listens as long as the test runs.
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	s := &server{port: listener.Addr().(*net.TCPAddr).Port}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	begin := time.Now()
	err = s.sender(t, config.Mail{Encryption: config.MailStartTLS}).Check(ctx)
	if took := time.Since(begin); !errors.Is(err, context.DeadlineExceeded) || took > 5*time.Second {
		t.Errorf("Check() = %v after %s", err, took)
	}
}

func TestAMessageThatWasAcceptedIsNotSentAgain(t *testing.T) {
	for _, after := range []string{"closes", "busy", "drops"} {
		s := listen(t, config.MailNone)
		s.after = after
		if err := s.sender(t, config.Mail{Encryption: config.MailNone}).Send(t.Context(), request); err != nil {
			t.Errorf("the server %s: %v", after, err)
		}
		if messages, _ := s.kept(); len(messages) != 1 {
			t.Errorf("the server %s: %d messages", after, len(messages))
		}
	}
}

// Whatever fails gets into the log.
func TestAFailureDoesNotNameTheAddress(t *testing.T) {
	s := listen(t, config.MailNone)
	sender := s.sender(t, config.Mail{Encryption: config.MailNone})
	message := request
	for _, address := range []string{"nobody@example.org", "nobody @example.org"} {
		message.To = address
		err := sender.Send(t.Context(), message)
		if err == nil || strings.Contains(strings.ToLower(err.Error()), "nobody") {
			t.Errorf("error = %v", err)
		}
	}
	message.To = "nobody@example.org"
	if err := sender.Send(t.Context(), message); err == nil || !strings.Contains(err.Error(), "is unknown here") {
		t.Errorf("the error does not say why: %v", err)
	}
	stopped, stop := context.WithCancel(t.Context())
	stop()
	if err := sender.Send(stopped, request); !errors.Is(err, context.Canceled) {
		t.Errorf("error = %v", err)
	}
}

func TestWithoutAMailServerNothingHappens(t *testing.T) {
	sender, err := New(config.Mail{}, "https://gopura.example.org", "en")
	if err != nil {
		t.Fatal(err)
	}
	if err := sender.Send(t.Context(), request); err != nil {
		t.Error(err)
	}
}

func TestAServerThatIsSilentDoesNotHoldTheMessageForever(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0") //nolint:noctx // It listens as long as the test runs.
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close() //nolint:errcheck // Nothing depends on it.
	s := &server{port: listener.Addr().(*net.TCPAddr).Port}
	sender := s.sender(t, config.Mail{Encryption: config.MailNone})
	sender.patience = 200 * time.Millisecond
	start := time.Now()
	if err := sender.Send(t.Context(), request); err == nil {
		t.Error("sent")
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("it took %s", took)
	}
}

// parts returns the headers and the texts of a message, as a mail program shows them.
func parts(t *testing.T, message string) (header netmail.Header, plain, page string) {
	t.Helper()
	read, err := netmail.ReadMessage(strings.NewReader(message))
	if err != nil {
		t.Fatal(err)
	}
	_, values, err := mime.ParseMediaType(read.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(read.Body, values["boundary"])
	texts := map[string]string{}
	for {
		part, err := reader.NextRawPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(quotedprintable.NewReader(part))
		if err != nil {
			t.Fatal(err)
		}
		kind, _, _ := mime.ParseMediaType(part.Header.Get("Content-Type"))
		texts[kind] = string(text)
	}
	return read.Header, texts["text/plain"], texts["text/html"]
}

func sent(t *testing.T, message Message) (header netmail.Header, plain, page string) {
	t.Helper()
	s := listen(t, config.MailNone)
	if err := s.sender(t, config.Mail{Encryption: config.MailNone}).Send(t.Context(), message); err != nil {
		t.Fatal(err)
	}
	messages, logins := s.kept()
	if len(messages) != 1 || len(logins) != 0 {
		t.Fatalf("messages %q, logins %q", messages, logins)
	}
	return parts(t, messages[0])
}

func TestANameCanNeitherChangeTheMessageNorItsPage(t *testing.T) {
	message := request
	message.Values = map[string]string{
		"person": "Eve\r\nBcc: all@example.org", "application": `<script>alert("{role}")</script>`, "role": "Reader", "date": "2027-06-08",
	}
	header, _, page := sent(t, message)
	if header.Get("Bcc") != "" || strings.ContainsAny(header.Get("Subject"), "\r\n") {
		t.Errorf("header = %v", header)
	}
	if strings.Contains(page, "<script") || !strings.Contains(page, "&lt;script&gt;") || !strings.Contains(page, "{role}") {
		t.Errorf("page = %s", page)
	}
}

func TestAMessageInTheLanguageOfItsReader(t *testing.T) {
	message := request
	message.Language = "hu"
	header, plain, page := sent(t, message)
	subject, err := new(mime.WordDecoder).DecodeHeader(header.Get("Subject"))
	if err != nil || subject != "Anna Kovács-Szentgyörgyi hozzáférést igényel: Wiki" {
		t.Errorf("subject = %q, %v", subject, err)
	}
	for name, want := range map[string]string{
		"From": `"Gopura" <gopura@example.org>`, "To": "<jane@example.org>", "Auto-Submitted": "auto-generated",
		"Message-Id": "<requested.1.2@gopura.example.org>", "User-Agent": "", "X-Mailer": "",
	} {
		if got := header.Get(name); got != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
	const link = "https://gopura.example.org/approvals/1"
	if !strings.Contains(plain, "eddig: 2027-06-08") || !strings.Contains(plain, link) ||
		!strings.Contains(page, `href="`+link+`"`) || !strings.Contains(page, "Igénylés megnyitása") {
		t.Errorf("plain = %s\npage = %s", plain, page)
	}
}

func TestEveryTextIsCompleteInEveryLanguage(t *testing.T) {
	sender, err := New(config.Mail{From: "gopura@example.org"}, "https://gopura.example.org", "en")
	if err != nil {
		t.Fatal(err)
	}
	for _, language := range config.Languages {
		if len(sender.texts[language]) != 12 {
			t.Errorf("%s has %d messages", language, len(sender.texts[language]))
		}
		for _, name := range []string{"requested", "deputy", "reminder", "passed_on", "approved", "rejected", "review", "review_reminder", "review_warning", "drift"} {
			message := request
			message.Language, message.Text = language, name
			letter, err := sender.write(message)
			if err != nil {
				t.Fatal(err)
			}
			var text strings.Builder
			if _, err := letter.WriteTo(&text); err != nil {
				t.Fatal(err)
			}
			_, plain, page := parts(t, text.String())
			if left := regexp.MustCompile(`\{\w+\}|Keycloak`).FindString(plain + page + strings.Join(letter.GetGenHeader("Subject"), "")); left != "" {
				t.Errorf("%s, %s contains %s", language, name, left)
			}
		}
	}
	if sender.Language("tlh") != "en" || sender.Language("") != "en" || sender.Language("hu") != "hu" {
		t.Error("another language than the one of the reader or of the installation")
	}
	if _, err := sender.write(Message{Text: "unknown"}); err == nil {
		t.Error("a message without a text")
	}
}
