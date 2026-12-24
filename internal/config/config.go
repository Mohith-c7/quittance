// Package config reads and validates configuration. Environment variables are the only source.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
)

// Names of the environment variables. `.env.example` documents each of them.
const (
	EnvVar                = "QUITTANCE_ENV"
	ListenAddrVar         = "QUITTANCE_LISTEN_ADDR"
	DatabaseURLVar        = "QUITTANCE_DATABASE_URL"
	MigrateDatabaseURLVar = "QUITTANCE_MIGRATE_DATABASE_URL"
	LogLevelVar           = "QUITTANCE_LOG_LEVEL"

	DNSResolversVar          = "QUITTANCE_DNS_RESOLVERS"
	VantageControlAddrVar    = "QUITTANCE_VANTAGE_CONTROL_ADDR"
	ConnectorAllowedCIDRsVar = "QUITTANCE_CONNECTOR_ALLOWED_CIDRS"
)

const defaultListenAddr = "127.0.0.1:8080"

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
	if err := errors.Join(commonErr, addrErr, dbErr); err != nil {
		return Server{}, err
	}
	return Server{Common: common, ListenAddr: addr, DatabaseURL: dbURL}, nil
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
