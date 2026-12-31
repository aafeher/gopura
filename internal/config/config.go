// Package config reads the settings from environment variables and files.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Not every server has a list of time zones.
)

const (
	prefix     = "GOPURA_"
	fileSuffix = "_FILE"
)

// Every setting of every command. A variable that is not listed is usually a typing error and is refused.
var settings = []string{
	"GOPURA_ADMINISTRATOR_EMAIL",
	"GOPURA_ADMINISTRATOR_FAMILY_NAME",
	"GOPURA_ADMINISTRATOR_GIVEN_NAME",
	"GOPURA_ADMINISTRATOR_PASSWORD",
	"GOPURA_ADMINISTRATOR_USERNAME",
	"GOPURA_CERTIFICATE",
	"GOPURA_DATABASE_PASSWORD",
	"GOPURA_DATABASE_URL",
	"GOPURA_INTERNAL_LISTEN",
	"GOPURA_KEY",
	"GOPURA_KEYCLOAK_NOTIFY_URL",
	"GOPURA_KEYCLOAK_SETUP_SECRET",
	"GOPURA_KEYCLOAK_URL",
	"GOPURA_LANGUAGE",
	"GOPURA_LISTEN",
	"GOPURA_LOG_LEVEL",
	"GOPURA_MAIL_ENCRYPTION",
	"GOPURA_MAIL_FROM",
	"GOPURA_MAIL_HOST",
	"GOPURA_MAIL_PASSWORD",
	"GOPURA_MAIL_PORT",
	"GOPURA_MAIL_USER",
	"GOPURA_PROXY",
	"GOPURA_STATUS_FOLDER",
	"GOPURA_TIME_ZONE",
	"GOPURA_URL",
}

// These are accepted from files only.
var secrets = []string{"GOPURA_ADMINISTRATOR_PASSWORD", "GOPURA_DATABASE_PASSWORD", "GOPURA_KEY", "GOPURA_KEYCLOAK_SETUP_SECRET", "GOPURA_MAIL_PASSWORD"}

// Database says how to reach PostgreSQL.
type Database struct {
	// URL contains the user, but never the password.
	URL      string
	Password Secret
}

// Keycloak says how to reach and set up the sign-in engine.
type Keycloak struct {
	// URL is the address that the portal uses, not the one for browsers.
	URL string
	// NotifyURL is the address of the portal for the engine. It is empty if the engine cannot reach the portal.
	NotifyURL string
	// Key belongs to the installation. The keys of the portal are derived from it.
	Key Secret
	// SetupSecret opens the temporary access that the engine has at its first start.
	SetupSecret Secret
}

// The ways to protect the connection to the mail server.
const (
	MailStartTLS = "starttls" // Begins in the clear and must switch to TLS.
	MailTLS      = "tls"      // TLS from the first byte.
	MailNone     = "none"
)

// Mail says how to reach the mail server. Without a host there is none, and nothing is sent.
type Mail struct {
	Host       string
	Port       int
	Encryption string
	// User is empty if the server asks for no password.
	User string
	// PasswordFile contains the password. It is read for every message, so that a new one counts without a restart.
	PasswordFile string
	// From is the address of the sender.
	From string
}

// Languages are those of the interface, the sign-in pages and the e-mails.
var Languages = []string{"en", "hu"}

// Administrator is the person who becomes the first administrator. Without a user name there is none.
type Administrator struct {
	Username, Email, GivenName, FamilyName string
	// Password works for the first sign-in only.
	Password Secret
}

// Entrance says how visitors get to the portal. The portal needs it only to check that way.
type Entrance struct {
	// Proxy is the host name of the proxy for the portal. If it is empty, nothing is known about the way.
	Proxy string
	// TLS says that this proxy has the certificate, and not another one in front of it.
	TLS bool
}

// Migrate holds the settings of the command migrate.
type Migrate struct {
	Database Database
	LogLevel slog.Level
}

// LoadMigrate reads the settings of the command migrate, in the same way as Load.
func LoadMigrate(environ []string) (Migrate, error) {
	r := newReader(environ)
	c := Migrate{
		Database: r.database(),
		LogLevel: r.logLevel("GOPURA_LOG_LEVEL", slog.LevelInfo),
	}
	if err := r.err(); err != nil {
		return Migrate{}, err
	}
	return c, nil
}

// CheckLog holds the settings of the command check-log.
type CheckLog struct {
	Database Database
	// Key is the key of the installation.
	Key Secret
}

// LoadCheckLog reads the settings of the command check-log, in the same way as Load.
func LoadCheckLog(environ []string) (CheckLog, error) {
	r := newReader(environ)
	c := CheckLog{Database: r.database(), Key: r.key()}
	if err := r.err(); err != nil {
		return CheckLog{}, err
	}
	return c, nil
}

// Health holds the settings of the command health.
type Health struct {
	// InternalListen is the address on which the running portal answers health checks.
	InternalListen string
}

// LoadHealth reads the settings of the command health, in the same way as Load. It needs no database.
func LoadHealth(environ []string) (Health, error) {
	r := newReader(environ)
	c := Health{InternalListen: r.internalListen()}
	if strings.HasSuffix(c.InternalListen, ":0") {
		r.fail("GOPURA_INTERNAL_LISTEN: the port 0 does not say where the portal answers")
	}
	if err := r.err(); err != nil {
		return Health{}, err
	}
	return c, nil
}

// Config holds the settings of the portal.
type Config struct {
	// URL is the address of the portal in the browser, without a slash at the end.
	URL string
	// Listen is the address for the proxy.
	Listen string
	// InternalListen is the address for health checks. It must not be reachable from outside.
	InternalListen string
	Database       Database
	Keycloak       Keycloak
	Mail           Mail
	Entrance       Entrance
	// StatusFolder is where the scripts on the server say what they have done, or empty.
	StatusFolder string
	// Language is for everybody who has not chosen one and whose browser asks for none that exists.
	Language string
	// TimeZone is the one of the organization. A day ends when it ends there.
	TimeZone      *time.Location
	Administrator Administrator
	LogLevel      slog.Level
}

// Load reads the settings from variables in the form "NAME=value", as os.Environ returns them.
// The error names every problem, not only the first one.
func Load(environ []string) (Config, error) {
	r := newReader(environ)
	c := Config{
		URL:            r.publicURL(),
		Listen:         r.address("GOPURA_LISTEN", "127.0.0.1:8080"),
		InternalListen: r.internalListen(),
		Database:       r.database(),
		Keycloak:       r.keycloak(),
		Mail:           r.mail(),
		Entrance:       r.entrance(),
		Language:       r.language(),
		TimeZone:       r.timeZone(),
		Administrator:  r.administrator(),
		LogLevel:       r.logLevel("GOPURA_LOG_LEVEL", slog.LevelInfo),
	}
	c.StatusFolder, _ = r.text("GOPURA_STATUS_FOLDER")
	if c.Listen == c.InternalListen && !strings.HasSuffix(c.Listen, ":0") {
		r.fail("GOPURA_LISTEN and GOPURA_INTERNAL_LISTEN must differ")
	}
	if err := r.err(); err != nil {
		return Config{}, err
	}
	return c, nil
}

// reader looks settings up and collects the problems.
// PGPORT, PGOPTIONS and others. The driver reads them itself wherever the address says nothing.
var driverVariable = regexp.MustCompile(`^PG[A-Z]+$`)

type reader struct {
	values   map[string]string
	driver   []string // Variables that would change how the PostgreSQL driver connects.
	problems []error
}

func newReader(environ []string) *reader {
	r := &reader{values: map[string]string{}}
	for _, variable := range environ {
		name, value, _ := strings.Cut(variable, "=")
		if strings.HasPrefix(name, prefix) {
			r.values[name] = value
		}
		if driverVariable.MatchString(name) {
			r.driver = append(r.driver, name)
		}
	}
	return r
}

func (r *reader) fail(format string, args ...any) {
	r.problems = append(r.problems, fmt.Errorf(format, args...))
}

// err returns all problems, including unknown variables and secrets that are not in a file.
func (r *reader) err() error {
	var wrong []error
	for name := range r.values {
		if slices.Contains(secrets, name) {
			wrong = append(wrong, fmt.Errorf("%s: secrets are read from files only, set %s", name, name+fileSuffix))
		}
		if !slices.Contains(settings, strings.TrimSuffix(name, fileSuffix)) {
			wrong = append(wrong, fmt.Errorf("%s: unknown setting", name))
		}
	}
	slices.SortFunc(wrong, func(a, b error) int { return strings.Compare(a.Error(), b.Error()) })
	return errors.Join(append(r.problems, wrong...)...)
}

// text returns a setting from its variable, or from the file that NAME_FILE points to.
// The second result is false if there is none, or if it cannot be used.
func (r *reader) text(name string) (string, bool) {
	value, direct := r.values[name]
	path, inFile := r.values[name+fileSuffix]
	switch {
	case direct && inFile:
		r.fail("%s and %s are both set, use one", name, name+fileSuffix)
		return "", false
	case inFile:
		return r.file(name+fileSuffix, path, "the file "+path)
	case direct && value == "":
		r.fail("%s: empty value", name)
		return "", false
	}
	return value, direct
}

// file reads a setting from a file. Errors contain the description, not the path.
func (r *reader) file(name, path, description string) (string, bool) {
	content, err := os.ReadFile(path) //nolint:gosec // The operator chooses the path.
	if err != nil {
		if pathError, ok := errors.AsType[*fs.PathError](err); ok {
			err = pathError.Err
		}
		r.fail("%s: cannot read %s: %w", name, description, err)
		return "", false
	}
	value := strings.TrimRight(string(content), "\r\n")
	if value == "" {
		r.fail("%s: %s is empty", name, description)
		return "", false
	}
	return value, true
}

// secret returns a required setting that is accepted from a file only.
func (r *reader) secret(name string) Secret {
	if _, direct := r.values[name]; direct {
		return Secret{} // err reports it.
	}
	path, inFile := r.values[name+fileSuffix]
	if !inFile {
		r.fail("%s: not set", name+fileSuffix)
		return Secret{}
	}
	// The path stays out of errors: somebody may have put the secret itself there.
	value, _ := r.file(name+fileSuffix, path, "the file it points to")
	return NewSecret(value)
}

func (r *reader) database() Database {
	const name = "GOPURA_DATABASE_URL"
	db := Database{Password: r.secret("GOPURA_DATABASE_PASSWORD")}
	for _, variable := range r.driver {
		r.fail("%s: not supported, use %s", variable, name)
	}
	value, ok := r.text(name)
	if !ok {
		if _, given := r.values[name]; !given && r.values[name+fileSuffix] == "" {
			r.fail("%s: not set", name)
		}
		return db
	}
	if err := checkDatabaseURL(value); err != nil {
		r.fail("%s: %w", name, err)
		return db
	}
	db.URL = value
	return db
}

// checkDatabaseURL refuses what is unsafe or would be changed silently by defaults of the driver.
// Errors do not contain the address, because somebody may have put the password there.
func checkDatabaseURL(value string) error {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return errors.New("not an address like postgres://user@host:5432/database?sslmode=verify-full")
	}
	if _, set := u.User.Password(); set {
		return errors.New("contains a password, use GOPURA_DATABASE_PASSWORD_FILE")
	}
	switch {
	case u.User.Username() == "":
		return errors.New("the user is missing")
	case u.Hostname() == "":
		return errors.New("the host is missing")
	case strings.Trim(u.Path, "/") == "":
		return errors.New("the name of the database is missing")
	}
	options, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return errors.New("the options after \"?\" cannot be read")
	}
	for option := range options {
		if option != "sslmode" && option != "sslrootcert" {
			return fmt.Errorf("the option %q is not supported", option)
		}
	}
	if mode := options["sslmode"]; len(mode) != 1 || (mode[0] != "disable" && mode[0] != "verify-full") {
		return errors.New("sslmode must be verify-full, or disable if the database is on the same server")
	}
	return nil
}

// A random value of 32 bytes, as setup.sh writes it.
var installationKey = regexp.MustCompile(`^[0-9a-f]{64}$`)

// key reads the key of the installation.
func (r *reader) key() Secret {
	const name = "GOPURA_KEY"
	key := r.secret(name)
	if value := key.Reveal(); value != "" && !installationKey.MatchString(value) {
		r.fail("%s: the file does not contain 64 hexadecimal digits", name+fileSuffix)
	}
	return key
}

func (r *reader) keycloak() Keycloak {
	const name = "GOPURA_KEYCLOAK_URL"
	k := Keycloak{Key: r.key(), SetupSecret: r.secret("GOPURA_KEYCLOAK_SETUP_SECRET")}
	if value, ok := r.text("GOPURA_KEYCLOAK_NOTIFY_URL"); ok {
		k.NotifyURL = r.serviceURL("GOPURA_KEYCLOAK_NOTIFY_URL", value, "http://gopura:8080")
	}
	value, ok := r.text(name)
	if !ok {
		if _, given := r.values[name]; !given && r.values[name+fileSuffix] == "" {
			r.fail("%s: not set", name)
		}
		return k
	}
	k.URL = r.serviceURL(name, value, "http://keycloak:8080")
	return k
}

// serviceURL checks the address of a service: only a host, without a slash at the end.
func (r *reader) serviceURL(name, value, example string) string {
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		// Without the value, because somebody may have put a password there.
		r.fail("%s: not an address like %s", name, example)
		return ""
	}
	return strings.TrimRight(value, "/")
}

// Only what a browser sends back unchanged: small letters, names with other letters in their "xn--" form, no zero before
// the port.
var publicAddress = regexp.MustCompile(`^https?://[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)*(:[1-9][0-9]{0,4})?$`)

// publicURL reads the address for browsers. It must look exactly as browsers send it, because it is compared.
func (r *reader) publicURL() string {
	const name = "GOPURA_URL"
	value, ok := r.text(name)
	if !ok {
		if _, given := r.values[name]; !given && r.values[name+fileSuffix] == "" {
			r.fail("%s: not set", name)
		}
		return ""
	}
	u, err := url.Parse(value)
	if err != nil || !publicAddress.MatchString(value) || !usablePort(u.Port()) ||
		(u.Scheme == "https" && u.Port() == "443") || (u.Scheme == "http" && u.Port() == "80") {
		// Without the value, because somebody may have put a password there.
		r.fail("%s: not an address like https://gopura.example.org, in small letters and without anything behind the name", name)
		return ""
	}
	// Browsers keep a protected cookie without TLS only there.
	if u.Scheme == "http" && u.Hostname() != "localhost" {
		r.fail("%s: must begin with https://, http:// works only for localhost", name)
		return ""
	}
	return value
}

// usablePort accepts no port too.
func usablePort(port string) bool {
	number, err := strconv.Atoi(port)
	return port == "" || (err == nil && number > 0 && number < 1<<16)
}

var hostName = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?(\.[A-Za-z0-9_]([A-Za-z0-9_-]*[A-Za-z0-9_])?)*$`)

func (r *reader) mail() Mail {
	const host, port, encryption, user, from = "GOPURA_MAIL_HOST", "GOPURA_MAIL_PORT", "GOPURA_MAIL_ENCRYPTION", "GOPURA_MAIL_USER", "GOPURA_MAIL_FROM"
	// Every installation has the file, also one without a mail server or a user.
	const password = "GOPURA_MAIL_PASSWORD" + fileSuffix
	m := Mail{Encryption: MailStartTLS}
	var ok bool
	if m.Host, ok = r.text(host); !ok {
		for _, name := range []string{port, encryption, user, from} {
			_, direct := r.values[name]
			_, inFile := r.values[name+fileSuffix]
			if direct || inFile {
				r.fail("%s: useless without %s", name, host)
			}
		}
		return Mail{}
	}
	if !hostName.MatchString(m.Host) && net.ParseIP(m.Host) == nil {
		r.fail("%s: %q is not a host name like mail.example.org", host, m.Host)
	}
	if value, ok := r.text(encryption); ok {
		m.Encryption = value
	}
	switch m.Encryption {
	case MailStartTLS:
		m.Port = 587
	case MailTLS:
		m.Port = 465
	case MailNone:
		m.Port = 25
	default:
		r.fail("%s: %q is none of starttls, tls, none", encryption, m.Encryption)
	}
	if value, ok := r.text(port); ok {
		number, err := strconv.ParseUint(value, 10, 16)
		if err != nil || number == 0 {
			r.fail("%s: %q is not a port", port, value)
		}
		m.Port = int(number)
	}
	m.User, _ = r.text(user)
	if m.User != "" && m.Encryption == MailNone {
		r.fail("%s: the password would be sent without encryption, see %s", user, encryption)
	}
	if m.User != "" {
		if m.PasswordFile = r.values[password]; m.PasswordFile == "" {
			r.fail("%s: not set, but %s is", password, user)
		}
	}
	if m.From, ok = r.text(from); !ok {
		if _, given := r.values[from]; !given && r.values[from+fileSuffix] == "" {
			r.fail("%s: not set", from)
		}
	} else if address, err := mail.ParseAddress(m.From); err != nil || address.Address != m.From {
		r.fail("%s: %q is not an address like gopura@example.org", from, m.From)
	}
	return m
}

func (r *reader) entrance() Entrance {
	const proxy, certificate = "GOPURA_PROXY", "GOPURA_CERTIFICATE"
	var e Entrance
	e.Proxy, _ = r.text(proxy)
	if e.Proxy != "" && !hostName.MatchString(e.Proxy) {
		r.fail("%s: %q is not a host name", proxy, e.Proxy)
	}
	switch value, ok := r.text(certificate); value {
	case "automatic", "own":
		e.TLS = true
	case "behind-proxy":
	default:
		if ok {
			r.fail("%s: %q is none of automatic, own, behind-proxy", certificate, value)
		} else if e.Proxy != "" {
			r.fail("%s: not set, but %s is", certificate, proxy)
		}
	}
	return e
}

func (r *reader) language() string {
	const name = "GOPURA_LANGUAGE"
	value, ok := r.text(name)
	if !ok {
		return Languages[0]
	}
	if !slices.Contains(Languages, value) {
		r.fail("%s: %q is none of %s", name, value, strings.Join(Languages, ", "))
	}
	return value
}

func (r *reader) timeZone() *time.Location {
	const name = "GOPURA_TIME_ZONE"
	value, ok := r.text(name)
	if !ok {
		return time.UTC
	}
	zone, err := time.LoadLocation(value)
	if err != nil || value == time.Local.String() { // The one of the server would change with the server.
		r.fail("%s: %q is not a time zone such as Europe/Budapest", name, value)
		return time.UTC
	}
	return zone
}

// The rules of the sign-in engine for user names, without the characters that need care elsewhere.
var userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]+[a-z0-9]$`)

// administrator reads the four settings of the first administrator, all or none. The errors do not repeat their values,
// because they are personal data.
func (r *reader) administrator() Administrator {
	const (
		user   = "GOPURA_ADMINISTRATOR_USERNAME"
		email  = "GOPURA_ADMINISTRATOR_EMAIL"
		given  = "GOPURA_ADMINISTRATOR_GIVEN_NAME"
		family = "GOPURA_ADMINISTRATOR_FAMILY_NAME"
	)
	var missing []string
	names := []string{user, email, given, family}
	for _, name := range names {
		_, direct := r.values[name]
		_, inFile := r.values[name+fileSuffix]
		if !direct && !inFile {
			missing = append(missing, name)
		}
	}
	if len(missing) == len(names) {
		// The password alone means nothing: its file is there in every installation.
		return Administrator{}
	}
	for _, name := range missing {
		r.fail("%s: not set, but another setting of the first administrator is", name)
	}
	a := Administrator{Password: r.secret("GOPURA_ADMINISTRATOR_PASSWORD")}
	a.Username, _ = r.text(user)
	a.Email, _ = r.text(email)
	a.GivenName, _ = r.text(given)
	a.FamilyName, _ = r.text(family)
	if a.Username != "" && !userName.MatchString(a.Username) {
		r.fail("%s: not at least three small letters, digits, dots, hyphens or underscores", user)
	}
	if address, err := mail.ParseAddress(a.Email); a.Email != "" && (err != nil || address.Address != a.Email) {
		r.fail("%s: not an address like jane@example.org", email)
	}
	return a
}

func (r *reader) internalListen() string {
	return r.address("GOPURA_INTERNAL_LISTEN", "127.0.0.1:8081")
}

func (r *reader) address(name, fallback string) string {
	value, ok := r.text(name)
	if !ok {
		return fallback
	}
	_, port, err := net.SplitHostPort(value)
	if err == nil {
		_, err = strconv.ParseUint(port, 10, 16)
	}
	if err != nil {
		r.fail("%s: %q is not an address like 127.0.0.1:8080 or :8080", name, value)
	}
	return value
}

func (r *reader) logLevel(name string, fallback slog.Level) slog.Level {
	value, ok := r.text(name)
	if !ok {
		return fallback
	}
	levels := map[string]slog.Level{
		"debug": slog.LevelDebug,
		"info":  slog.LevelInfo,
		"warn":  slog.LevelWarn,
		"error": slog.LevelError,
	}
	level, ok := levels[value]
	if !ok {
		r.fail("%s: %q is none of debug, info, warn, error", name, value)
	}
	return level
}
