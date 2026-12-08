package store

import (
	"crypto/tls"
	"crypto/x509"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/OpenRAE/rae/implementations/go/base/fault"
)

// PostgreSQLConfig supplies the host-owned PostgreSQL ledger settings.
type PostgreSQLConfig struct {
	Host, Database, User, Namespace, TLSMode      string
	Port                                          uint16
	ConnectTimeout, StatementTimeout, LockTimeout time.Duration
}

var (
	pgIdentifier       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_.-]{0,62}$`)
	pgNamespace        = regexp.MustCompile(`^[a-z][a-z0-9_]{0,62}$`)
	errInvalidPostgres = fault.New(fault.InvalidInput, "runtime-store-postgresql-config-invalid", nil)
)

func postgresqlOptions(input PostgreSQLConfig, password string) (PostgreSQLConfig, *pgx.ConnConfig, error) {
	config := postgresqlDefaults(input)
	if !validPostgresSettings(config) || os.Getenv("PGSERVICE") != "" {
		return PostgreSQLConfig{}, nil, errInvalidPostgres
	}
	// The driver requires a parsed configuration. A closed constant prevents
	// ambient passfiles and TLS paths from becoming credential sources.
	driver, err := pgx.ParseConfig("host=localhost port=5432 dbname=ledger user=ledger passfile=/dev/null " +
		"connect_timeout=2 sslmode=disable sslcertmode=disable sslnegotiation=postgres " +
		"target_session_attrs=any min_protocol_version=3.0 max_protocol_version=3.0 channel_binding=prefer require_auth=''")
	if err != nil {
		return PostgreSQLConfig{}, nil, errInvalidPostgres
	}
	driver.Host, driver.Port, driver.User, driver.Database, driver.Password = config.Host, config.Port, config.User, config.Database, password
	driver.ConnectTimeout = config.ConnectTimeout
	driver.RuntimeParams = map[string]string{
		"search_path":        "pg_catalog",
		"statement_timeout":  strconv.FormatInt(config.StatementTimeout.Milliseconds(), 10),
		"lock_timeout":       strconv.FormatInt(config.LockTimeout.Milliseconds(), 10),
		"synchronous_commit": "on",
	}
	driver.MaxProtocolMessageBodyLen = maxCellBytes + (1 << 20)
	driver.TLSConfig = postgresqlTLS(config)
	return config, driver, nil
}

func postgresqlDefaults(config PostgreSQLConfig) PostgreSQLConfig {
	if config.Port == 0 {
		config.Port = 5432
	}
	if config.TLSMode == "" {
		config.TLSMode = "verify-full"
	}
	if config.ConnectTimeout == 0 {
		config.ConnectTimeout = defaultStoreTimeout
	}
	if config.StatementTimeout == 0 {
		config.StatementTimeout = defaultStoreTimeout
	}
	if config.LockTimeout == 0 {
		config.LockTimeout = time.Second
	}
	return config
}

func validPostgresSettings(config PostgreSQLConfig) bool {
	if config.Host == "" || !utf8.ValidString(config.Host) || utf8.RuneCountInString(config.Host) > 255 ||
		strings.ContainsFunc(config.Host, func(r rune) bool { return unicode.IsSpace(r) || r < 32 }) {
		return false
	}
	if !pgIdentifier.MatchString(config.Database) || !pgIdentifier.MatchString(config.User) {
		return false
	}
	if namespace := config.Namespace; namespace != "" &&
		(!pgNamespace.MatchString(namespace) || namespace == defaultPGNamespace || namespace == "information_schema" || strings.HasPrefix(namespace, "pg_")) {
		return false
	}
	for _, budget := range []time.Duration{config.ConnectTimeout, config.StatementTimeout, config.LockTimeout} {
		if budget < time.Millisecond || budget > (1<<31-1)*time.Millisecond || budget%time.Millisecond != 0 {
			return false
		}
	}
	switch config.TLSMode {
	case "verify-full":
		return true
	case "verify-ca", "require", "disable":
		return localPostgresEndpoint(config.Host)
	default:
		return false
	}
}

func localPostgresEndpoint(host string) bool {
	if filepath.IsAbs(host) {
		return true
	}
	address, err := netip.ParseAddr(host)
	return err == nil && address.Unmap().IsLoopback()
}

func postgresqlTLS(config PostgreSQLConfig) *tls.Config {
	if config.TLSMode == "disable" {
		return nil
	}
	settings := &tls.Config{ServerName: config.Host, MinVersion: tls.VersionTLS12}
	switch config.TLSMode {
	case "verify-ca":
		// verify-ca validates the certificate chain without binding its name.
		settings.InsecureSkipVerify = true
		settings.VerifyConnection = verifyPostgreSQLChain
	case "require":
		settings.InsecureSkipVerify = true
	}
	return settings
}

func verifyPostgreSQLChain(state tls.ConnectionState) error {
	if len(state.PeerCertificates) == 0 {
		return errInvalidPostgres
	}
	options := x509.VerifyOptions{Intermediates: x509.NewCertPool()}
	for _, cert := range state.PeerCertificates[1:] {
		options.Intermediates.AddCert(cert)
	}
	_, err := state.PeerCertificates[0].Verify(options)
	if err != nil {
		return errInvalidPostgres
	}
	return nil
}
