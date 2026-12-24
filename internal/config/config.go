// Package config reads and validates configuration. Environment variables are the only source.
package config

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Mohith-c7/quittance/internal/secrets"
)

// Names of the environment variables. `.env.example` documents each of them.
const (
	EnvVar                = "QUITTANCE_ENV"
	ListenAddrVar         = "QUITTANCE_LISTEN_ADDR"
	DatabaseURLVar        = "QUITTANCE_DATABASE_URL"
	MigrateDatabaseURLVar = "QUITTANCE_MIGRATE_DATABASE_URL"
	LogLevelVar           = "QUITTANCE_LOG_LEVEL"

	SessionIdleTimeoutVar     = "QUITTANCE_SESSION_IDLE_TIMEOUT"
	SessionAbsoluteTimeoutVar = "QUITTANCE_SESSION_ABSOLUTE_TIMEOUT"
	TrustedProxiesVar         = "QUITTANCE_TRUSTED_PROXIES"
	SetupTokenVar             = "QUITTANCE_SETUP_TOKEN"

	MasterKeyVar     = "QUITTANCE_MASTER_KEY"
	MasterKeyFileVar = "QUITTANCE_MASTER_KEY_FILE"

	DNSResolversVar          = "QUITTANCE_DNS_RESOLVERS"
	VantageControlAddrVar    = "QUITTANCE_VANTAGE_CONTROL_ADDR"
	ConnectorAllowedCIDRsVar = "QUITTANCE_CONNECTOR_ALLOWED_CIDRS"

	VantageServerURLVar      = "QUITTANCE_VANTAGE_SERVER_URL"
	VantageStateFileVar      = "QUITTANCE_VANTAGE_STATE_FILE"
	VantageEnrolmentTokenVar = "QUITTANCE_VANTAGE_ENROLMENT_TOKEN"
)

const (
	defaultListenAddr             = "127.0.0.1:8080"
	defaultSessionIdleTimeout     = 30 * time.Minute
	defaultSessionAbsoluteTimeout = 12 * time.Hour

	minSessionTimeout         = time.Minute
	maxSessionAbsoluteTimeout = 30 * 24 * time.Hour

	// A generated token has 43 characters.
	minSetupTokenLength = 32

	// The key has 44 characters. The rest is room for white space.
	maxMasterKeyFileBytes = 1024
)

// Environment is the kind of deployment.
type Environment string

const (
	Production  Environment = "production"
	Development Environment = "development"
)

const redacted = "[redacted]"

// Secret is a string that must never reach a log, an error message or an API response. Every usual way
// of printing or encoding it yields a placeholder; Reveal is the only way to read it.
type Secret string

// Reveal returns the secret value.
func (s Secret) Reveal() string { return string(s) }

func (Secret) String() string               { return redacted }
func (Secret) GoString() string             { return redacted }
func (Secret) LogValue() slog.Value         { return slog.StringValue(redacted) }
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Common is the configuration every subcommand needs.
type Common struct {
	Environment Environment
	LogLevel    slog.Level
}

// Server is the configuration of `quittance server`.
type Server struct {
	Common
	ListenAddr string
	// DatabaseURL connects as the unprivileged runtime role.
	DatabaseURL Secret
	// MasterKey protects the private keys in the database.
	MasterKey *secrets.MasterKey
	Access
	// Checks is for the vantage point inside the server.
	Checks Checks
}

// Vantage is the configuration of `quittance vantage`.
type Vantage struct {
	Common
	// ServerURL is where the server is reached: scheme, host and perhaps a port.
	ServerURL *url.URL
	// StateFile keeps the private key and the credential.
	StateFile string
	// EnrolmentToken is needed once, as long as there is no state file. It is empty if it is not set.
	EnrolmentToken Secret
	Checks         Checks
}

// Host is the configuration of the commands that an operator runs on the host, against the database of the server.
// They read the same variables as the server, but only these, and work without the master key.
type Host struct {
	Common
	DatabaseURL Secret
}

// Access is the configuration of sign-in and set-up.
type Access struct {
	SessionIdleTimeout     time.Duration
	SessionAbsoluteTimeout time.Duration
	// TrustedProxies are the peers whose X-Forwarded-For header is believed.
	TrustedProxies []netip.Prefix
	// SetupToken is empty unless the operator chose one; the server then generates it.
	SetupToken Secret
}

// Migrate is the configuration of `quittance migrate`.
type Migrate struct {
	Common
	// DatabaseURL connects as the role that owns the schema.
	DatabaseURL Secret
}

// Getenv has the signature of os.Getenv; an unset variable and an empty one are treated alike.
type Getenv func(string) string

// LoadServer reads the configuration of the server. The error lists every problem, not just the first.
func LoadServer(getenv Getenv) (Server, error) {
	common, commonErr := LoadCommon(getenv)
	addr, addrErr := LoadListenAddr(getenv)
	dbURL, dbErr := databaseURL(getenv, DatabaseURLVar)
	masterKey, keyErr := loadMasterKey(getenv)
	access, accessErr := LoadAccess(getenv)
	checks, checksErr := LoadChecks(getenv)
	if err := errors.Join(commonErr, addrErr, dbErr, keyErr, accessErr, checksErr); err != nil {
		return Server{}, err
	}
	return Server{Common: common, ListenAddr: addr, DatabaseURL: dbURL, MasterKey: masterKey, Access: access, Checks: checks}, nil
}

// LoadVantage reads the configuration of a remote vantage point. The error lists every problem, not just the first.
func LoadVantage(getenv Getenv) (Vantage, error) {
	common, commonErr := LoadCommon(getenv)
	server, serverErr := vantageServerURL(getenv)
	checks, checksErr := LoadChecks(getenv)
	var stateErr error
	stateFile := getenv(VantageStateFileVar)
	if stateFile == "" {
		stateErr = fmt.Errorf("%s is required: the file in which the vantage point keeps its key", VantageStateFileVar)
	}
	if err := errors.Join(commonErr, serverErr, stateErr, checksErr); err != nil {
		return Vantage{}, err
	}
	return Vantage{
		Common: common, ServerURL: server, StateFile: stateFile, EnrolmentToken: Secret(getenv(VantageEnrolmentTokenVar)), Checks: checks,
	}, nil
}

// vantageServerURL does not repeat the value: somebody may have put a password into it.
func vantageServerURL(getenv Getenv) (*url.URL, error) {
	v := getenv(VantageServerURLVar)
	if v == "" {
		return nil, fmt.Errorf("%s is required, for example https://quittance.example.com", VantageServerURLVar)
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil ||
		strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, fmt.Errorf("%s must be the address of the server and nothing else, such as https://quittance.example.com (value not shown)", VantageServerURLVar)
	}
	return &url.URL{Scheme: u.Scheme, Host: u.Host}, nil
}

// LoadHost reads the configuration of a command on the host.
func LoadHost(getenv Getenv) (Host, error) {
	common, commonErr := LoadCommon(getenv)
	dbURL, dbErr := databaseURL(getenv, DatabaseURLVar)
	if err := errors.Join(commonErr, dbErr); err != nil {
		return Host{}, err
	}
	return Host{Common: common, DatabaseURL: dbURL}, nil
}

// loadMasterKey accepts exactly one of the two variables: with both set, one could be an old key, and which one counts
// would be a guess. No error contains the value of either: whoever mixes up the two names puts the key into the variable for
// the file.
func loadMasterKey(getenv Getenv) (*secrets.MasterKey, error) {
	value, file := getenv(MasterKeyVar), getenv(MasterKeyFileVar)
	name := MasterKeyVar
	switch {
	case value == "" && file == "":
		return nil, fmt.Errorf("%s or %s is required; .env.example says how to generate a key", MasterKeyVar, MasterKeyFileVar)
	case value != "" && file != "":
		return nil, fmt.Errorf("only one of %s and %s may be set", MasterKeyVar, MasterKeyFileVar)
	case file != "":
		name = MasterKeyFileVar
		b, err := readMasterKeyFile(file)
		if err != nil {
			return nil, fmt.Errorf("%s: cannot use the file that it names (value not shown): %w", MasterKeyFileVar, err)
		}
		value = string(b)
	}
	key, err := secrets.ParseMasterKey(value)
	if err != nil {
		return nil, fmt.Errorf("%s: %w; it must be 32 random bytes in base64 (value not shown)", name, err)
	}
	return key, nil
}

// readMasterKeyFile returns errors without the name of the file.
func readMasterKeyFile(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, withoutPath(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxMasterKeyFileBytes+1))
	if err != nil {
		return nil, withoutPath(err)
	}
	if len(b) > maxMasterKeyFileBytes {
		return nil, errors.New("it is too large to be a key")
	}
	return b, nil
}

func withoutPath(err error) error {
	if pathErr, ok := errors.AsType[*fs.PathError](err); ok {
		return pathErr.Err
	}
	return err
}

// LoadAccess reads the settings of sign-in and set-up.
func LoadAccess(getenv Getenv) (Access, error) {
	idle, idleErr := duration(getenv, SessionIdleTimeoutVar, defaultSessionIdleTimeout)
	absolute, absoluteErr := duration(getenv, SessionAbsoluteTimeoutVar, defaultSessionAbsoluteTimeout)
	errs := []error{idleErr, absoluteErr}
	if idleErr == nil && absoluteErr == nil {
		switch {
		case absolute > maxSessionAbsoluteTimeout:
			errs = append(errs, fmt.Errorf("%s must not exceed %v", SessionAbsoluteTimeoutVar, maxSessionAbsoluteTimeout))
		case idle > absolute:
			errs = append(errs, fmt.Errorf("%s must not exceed %s", SessionIdleTimeoutVar, SessionAbsoluteTimeoutVar))
		}
	}
	proxies, err := trustedProxies(getenv(TrustedProxiesVar))
	errs = append(errs, err)
	token := getenv(SetupTokenVar)
	if token != "" && len(token) < minSetupTokenLength {
		errs = append(errs, fmt.Errorf("%s must have at least %d characters (value not shown)", SetupTokenVar, minSetupTokenLength))
	}
	if err := errors.Join(errs...); err != nil {
		return Access{}, err
	}
	return Access{
		SessionIdleTimeout: idle, SessionAbsoluteTimeout: absolute, TrustedProxies: proxies, SetupToken: Secret(token),
	}, nil
}

func duration(getenv Getenv, name string, fallback time.Duration) (time.Duration, error) {
	v := getenv(name)
	if v == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d < minSessionTimeout {
		return 0, fmt.Errorf("%s must be a duration of at least %v such as 30m or 12h, got %q", name, minSessionTimeout, v)
	}
	return d, nil
}

// trustedProxies reads a comma-separated list of CIDR ranges and single addresses.
func trustedProxies(list string) ([]netip.Prefix, error) {
	if list == "" {
		return nil, nil
	}
	var out []netip.Prefix
	for item := range strings.SplitSeq(list, ",") {
		item = strings.TrimSpace(item)
		p, err := netip.ParsePrefix(item)
		if err != nil {
			a, addrErr := netip.ParseAddr(item)
			if addrErr != nil || a.Zone() != "" {
				return nil, fmt.Errorf("%s must be a comma-separated list of CIDR ranges, got %q", TrustedProxiesVar, item)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		// Addresses are compared in their IPv4 form, which a range written as ::ffff:10.0.0.0/104 never matches.
		if p.Addr().Is4In6() {
			return nil, fmt.Errorf("%s: write %q as an IPv4 range", TrustedProxiesVar, item)
		}
		if p.Bits() == 0 {
			return nil, fmt.Errorf("%s must not contain %q: every client could then choose its own address", TrustedProxiesVar, item)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// LoadMigrate reads the configuration of the migration command.
func LoadMigrate(getenv Getenv) (Migrate, error) {
	common, commonErr := LoadCommon(getenv)
	dbURL, dbErr := databaseURL(getenv, MigrateDatabaseURLVar)
	if err := errors.Join(commonErr, dbErr); err != nil {
		return Migrate{}, err
	}
	return Migrate{Common: common, DatabaseURL: dbURL}, nil
}

// LoadCommon reads the settings shared by all subcommands.
func LoadCommon(getenv Getenv) (Common, error) {
	c := Common{Environment: Production, LogLevel: slog.LevelInfo}
	var errs []error

	switch v := getenv(EnvVar); Environment(v) {
	case "", Production:
	case Development:
		c.Environment = Development
	default:
		errs = append(errs, fmt.Errorf("%s must be %q or %q, got %q", EnvVar, Production, Development, v))
	}

	switch v := getenv(LogLevelVar); strings.ToLower(v) {
	case "", "info":
	case "debug":
		c.LogLevel = slog.LevelDebug
	case "warn":
		c.LogLevel = slog.LevelWarn
	case "error":
		c.LogLevel = slog.LevelError
	default:
		errs = append(errs, fmt.Errorf("%s must be debug, info, warn or error, got %q", LogLevelVar, v))
	}
	return c, errors.Join(errs...)
}

// LoadListenAddr reads the address the HTTP server binds to.
func LoadListenAddr(getenv Getenv) (string, error) {
	addr := getenv(ListenAddrVar)
	if addr == "" {
		return defaultListenAddr, nil
	}
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "", fmt.Errorf("%s must be host:port, got %q", ListenAddrVar, addr)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "", fmt.Errorf("%s must have a port between 0 and 65535, got %q", ListenAddrVar, port)
	}
	return addr, nil
}

// databaseURL never includes the value, or an error derived from it, in its own error: a malformed URL
// may still contain a password.
func databaseURL(getenv Getenv, name string) (Secret, error) {
	v := getenv(name)
	if v == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	u, err := url.Parse(v)
	if err != nil {
		return "", fmt.Errorf("%s is not a valid URL (value not shown; characters such as @ : / %% in a password must be percent-encoded)", name)
	}
	switch {
	case u.Scheme != "postgres" && u.Scheme != "postgresql":
		return "", fmt.Errorf("%s must start with postgres:// or postgresql://", name)
	case u.User == nil || u.User.Username() == "":
		return "", fmt.Errorf("%s must name a database role", name)
	case strings.Trim(u.Path, "/") == "":
		return "", fmt.Errorf("%s must name a database", name)
	}
	return Secret(v), nil
}
