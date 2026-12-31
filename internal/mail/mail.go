// Package mail sends the messages of the portal. Those about an account and its password come from the sign-in engine.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/wneessen/go-mail"

	"github.com/aafeher/gopura/internal/config"
	"github.com/aafeher/gopura/locales"
)

// page is written by "mise run gen", with the look of the messages of the sign-in engine.
//
//go:embed page.html
var page string

// Message is one message to one person.
type Message struct {
	// ID is the same if the message is sent again, so that a mail program can show it once.
	ID string
	To string
	// Language is empty if the person has not chosen one.
	Language string
	// Text is a name in mail.json, and Values are for its placeholders.
	Text   string
	Values map[string]string
	// Path is the page of the portal that the button opens.
	Path string
}

type text struct {
	Subject string `json:"subject"`
	Text    string `json:"text"`
	Button  string `json:"button"`
}

// Patience is how long the conversation with a mail server may take. Some look for viruses before they accept a message.
const Patience = time.Minute

// Sender passes messages on to the mail server.
type Sender struct {
	server   config.Mail
	portal   *url.URL
	language string
	texts    map[string]map[string]text
	page     *template.Template
	// roots is nil except in tests: then those of the system count.
	roots    *x509.CertPool
	patience time.Duration
}

// New returns a sender for the mail server of the installation. The address is the one of the portal in the browser.
func New(server config.Mail, address, language string) (*Sender, error) {
	portal, err := url.Parse(address)
	if err != nil {
		return nil, fmt.Errorf("read the address of the portal: %w", err)
	}
	s := &Sender{server: server, portal: portal, language: language, texts: map[string]map[string]text{}, patience: Patience}
	if s.page, err = template.New("page").Parse(page); err != nil {
		return nil, fmt.Errorf("read the page of the messages: %w", err)
	}
	for _, language := range config.Languages {
		content, err := locales.Mails.ReadFile(language + "/mail.json")
		if err != nil {
			return nil, fmt.Errorf("read the texts of the messages: %w", err)
		}
		texts := map[string]text{}
		decoder := json.NewDecoder(bytes.NewReader(content))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&texts); err != nil {
			return nil, fmt.Errorf("read the texts of the messages in %q: %w", language, err)
		}
		s.texts[language] = texts
	}
	return s, nil
}

// Language returns the one that a message uses for somebody who has chosen this one, or none.
func (s *Sender) Language(chosen string) string {
	if slices.Contains(config.Languages, chosen) {
		return chosen
	}
	return s.language
}

// Send passes a message on. Without a mail server nothing happens.
func (s *Sender) Send(ctx context.Context, message Message) error {
	if s.server.Host == "" {
		return nil
	}
	letter, err := s.write(message)
	if err != nil {
		return anonymous(ctx, err, message.To)
	}
	client, err := s.connection()
	if err != nil {
		return err
	}
	// Once the server has accepted the message, a connection that breaks is no reason to send it again.
	if err := client.DialAndSendWithContext(ctx, letter); err != nil && !letter.IsDelivered() {
		return anonymous(ctx, err, message.To)
	}
	return nil
}

// anonymous is an error for the log, where no address may be. The library and most mail servers repeat it, some only the part
// before the "@".
func anonymous(ctx context.Context, err error, address string) error {
	if ctx.Err() != nil {
		return fmt.Errorf("send a message: %w", ctx.Err())
	}
	text := err.Error()
	name, _, _ := strings.Cut(address, "@")
	for _, secret := range []string{regexp.QuoteMeta(address), `\b` + regexp.QuoteMeta(name) + `\b`} {
		text = regexp.MustCompile("(?i)"+secret).ReplaceAllLiteralString(text, "(address)")
	}
	return fmt.Errorf("send a message: %s", text)
}

// Check signs in at the mail server, and sends nothing.
func (s *Sender) Check(ctx context.Context) error {
	client, err := s.connection()
	if err != nil {
		return err
	}
	// The library looks at the context only until the connection is open. A server that then says nothing would hold it longer.
	done := make(chan error, 1)
	go func() {
		err := client.DialWithContext(ctx)
		if err == nil {
			_ = client.Close()
		}
		done <- err
	}()
	select {
	case err = <-done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("sign in at the mail server: %w", err)
	}
	return nil
}

func (s *Sender) write(message Message) (*mail.Msg, error) {
	words, ok := s.texts[s.Language(message.Language)][message.Text]
	if !ok {
		return nil, fmt.Errorf("there is no message %q", message.Text)
	}
	pairs := make([]string, 0, 2*len(message.Values))
	for name, value := range message.Values {
		pairs = append(pairs, "{"+name+"}", value)
	}
	values := strings.NewReplacer(pairs...)
	// A name may contain a line break, a subject may not.
	subject := strings.Join(strings.Fields(values.Replace(words.Subject)), " ")
	body := values.Replace(words.Text)
	link := s.portal.JoinPath(message.Path).String() //nolint:gosec // Our own paths, with an ID.
	var html strings.Builder
	if err := s.page.Execute(&html, map[string]string{"Subject": subject, "Text": body, "Button": words.Button, "Link": link}); err != nil {
		return nil, fmt.Errorf("write a message: %w", err)
	}

	letter := mail.NewMsg(mail.WithNoDefaultUserAgent())
	if err := letter.FromFormat("Gopura", s.server.From); err != nil {
		return nil, fmt.Errorf("write the sender: %w", err)
	}
	if err := letter.To(message.To); err != nil {
		return nil, fmt.Errorf("write the recipient: %w", err)
	}
	letter.Subject(subject)
	letter.SetDate()
	letter.SetMessageIDWithValue(message.ID + "@" + s.portal.Hostname())
	// So that nobody's note about a holiday comes back.
	letter.SetGenHeader("Auto-Submitted", "auto-generated")
	letter.SetBodyString(mail.TypeTextPlain, body+"\n\n"+link+"\n")
	letter.AddAlternativeString(mail.TypeTextHTML, html.String())
	return letter, nil
}

func (s *Sender) connection() (*mail.Client, error) {
	options := []mail.Option{
		mail.WithTimeout(s.patience), mail.WithPort(s.server.Port), mail.WithHELO(s.portal.Hostname()),
		mail.WithTLSConfig(&tls.Config{ServerName: s.server.Host, MinVersion: tls.VersionTLS12, RootCAs: s.roots}),
	}
	switch s.server.Encryption {
	case config.MailTLS:
		options = append(options, mail.WithSSL())
	case config.MailNone:
		options = append(options, mail.WithTLSPolicy(mail.NoTLS))
	default:
		options = append(options, mail.WithTLSPolicy(mail.TLSMandatory))
	}
	if s.server.User != "" {
		// At every message, so that a new password counts without a restart.
		password, err := os.ReadFile(s.server.PasswordFile)
		if err != nil {
			return nil, fmt.Errorf("read the password for the mail server: %w", err)
		}
		options = append(options, // Always encrypted, so the simplest are safe. A server that offers others too does not always know them.
			mail.WithOpportunisticSMTPAuth(mail.SMTPAuthPlain, mail.SMTPAuthLogin),
			mail.WithUsername(s.server.User), mail.WithPassword(strings.TrimRight(string(password), "\r\n")))
	}
	client, err := mail.NewClient(s.server.Host, options...)
	if err != nil {
		return nil, fmt.Errorf("prepare the connection to the mail server: %w", err)
	}
	return client, nil
}
