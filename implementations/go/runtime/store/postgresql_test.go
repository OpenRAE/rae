package store

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/OpenRAE/rae/implementations/go/runtime/provider"
	"github.com/OpenRAE/rae/implementations/go/runtime/provider/providertest"
)

const fixturePassword = "integration-only"

func TestPostgreSQLConfigAdmission(t *testing.T) {
	valid := PostgreSQLConfig{Host: "localhost", Database: "ledger", User: "ledger"}
	for _, c := range []struct {
		name   string
		modify func(*PostgreSQLConfig)
	}{
		{"empty host", func(c *PostgreSQLConfig) { c.Host = "" }},
		{"space", func(c *PostgreSQLConfig) { c.Host = "two hosts" }},
		{"dbname", func(c *PostgreSQLConfig) { c.Database = "db;select" }},
		{"role", func(c *PostgreSQLConfig) { c.User = "%bad" }},
		{"system schema", func(c *PostgreSQLConfig) { c.Namespace = "pg_catalog" }},
		{"public schema", func(c *PostgreSQLConfig) { c.Namespace = "public" }},
		{"invalid TLS", func(c *PostgreSQLConfig) { c.TLSMode = "prefer" }},
		{"invalid statement timeout", func(c *PostgreSQLConfig) { c.StatementTimeout = -time.Second }},
		{"invalid lock timeout", func(c *PostgreSQLConfig) { c.LockTimeout = time.Microsecond }},
		{"excessive connect timeout", func(c *PostgreSQLConfig) { c.ConnectTimeout = (1 << 31) * time.Millisecond }},
	} {
		t.Run(c.name, func(t *testing.T) {
			input := valid
			c.modify(&input)
			if _, err := NewPostgreSQL(input, "private-test-value"); !errors.Is(err, errInvalidPostgres) {
				t.Fatalf("configuration admission = %v, want invalid input", err)
			}
		})
	}
	t.Setenv("PGHOST", "untrusted")
	t.Setenv("PGPASSWORD", "ambient")
	t.Setenv("PGOPTIONS", "-c search_path=public")
	config, driver, err := postgresqlOptions(valid, "explicit")
	if err != nil {
		t.Fatal(err)
	}
	if driver.Host != valid.Host || driver.Password != "explicit" || driver.RuntimeParams["search_path"] != "pg_catalog" ||
		driver.TLSConfig == nil || driver.TLSConfig.InsecureSkipVerify || config.TLSMode != "verify-full" {
		t.Fatal("configured endpoint, password, namespace, or TLS boundary was replaced")
	}
	store, err := NewPostgreSQL(valid, "private-test-value")
	if err != nil {
		t.Fatal(err)
	}
	if identity := store.Identity(); len(identity.Coordinates) != 4 || identity.Coordinates[0] != valid.Host {
		t.Fatal("ledger coordinates contain values beyond the configured endpoint identity")
	}
	t.Setenv("PGSERVICE", "untrusted")
	if _, err := NewPostgreSQL(valid, "explicit"); !errors.Is(err, errInvalidPostgres) {
		t.Fatalf("service override = %v, want invalid input", err)
	}
}

func TestPostgreSQLDoesNotTakeCredentialsFromTheAmbientPassfile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passfile")
	if err := os.WriteFile(path, []byte("localhost:5432:ledger:ledger:fixture-value\n"), privateFile); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGPASSWORD", "")
	t.Setenv("PGPASSFILE", path)
	_, driver, err := postgresqlOptions(PostgreSQLConfig{Host: "localhost", Database: "ledger", User: "ledger"}, "")
	if err != nil || driver.Password != "" {
		t.Fatalf("an ambient passfile affected connection admission: %v", err)
	}
}

func TestPostgreSQLLocalVerifyCARejectsMissingAndUntrustedCertificates(t *testing.T) {
	_, driver, err := postgresqlOptions(PostgreSQLConfig{Host: "127.0.0.1", Database: "fixture", User: "fixture", TLSMode: "verify-ca"}, "")
	expectStoreError(t, err, nil)
	if driver.TLSConfig == nil || driver.TLSConfig.VerifyConnection == nil {
		t.Fatal("verify-ca did not install a certificate verification callback")
	}
	verify := driver.TLSConfig.VerifyConnection
	expectStoreError(t, verify(tls.ConnectionState{}), errInvalidPostgres)
	certificate := untrustedPostgreSQLCertificate(t)
	state := tls.ConnectionState{PeerCertificates: []*x509.Certificate{certificate, certificate}}
	expectStoreError(t, verify(state), errInvalidPostgres)
}

func untrustedPostgreSQLCertificate(t *testing.T) *x509.Certificate {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	expectStoreError(t, err, nil)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Untrusted PostgreSQL test fixture"},
		NotBefore:             time.Date(2000, time.January, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2100, time.January, 1, 0, 0, 0, 0, time.UTC),
		BasicConstraintsValid: true, IsCA: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, public, private)
	expectStoreError(t, err, nil)
	certificate, err := x509.ParseCertificate(der)
	expectStoreError(t, err, nil)
	return certificate
}

func TestPostgreSQLContract(t *testing.T) {
	providertest.TestStore(t, func(t *testing.T) provider.AtomicStore {
		t.Helper()
		return postgresFixture(t, postgresConfig(t))
	})
}

func TestPostgreSQLOwnership(t *testing.T) {
	ctx := t.Context()
	config := postgresConfig(t)
	first := postgresFixture(t, config)
	if err := first.AdmitRuntime(ctx, "target:stub", "run:default"); err != nil {
		t.Fatal(err)
	}
	competitor, err := NewPostgreSQL(config, fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	if _, competingErr := competitor.Acquire(ctx, "target:stub"); !errors.Is(competingErr, provider.ErrConflict) {
		t.Fatalf("competing lease = %v, want conflict", competingErr)
	}
	if initErr := InitializePostgreSQL(ctx, config, fixturePassword); !errors.Is(initErr, provider.ErrConflict) {
		t.Fatalf("bootstrap under live owner = %v, want conflict", initErr)
	}
	another := postgresFixture(t, postgresConfig(t))
	if admitErr := another.AdmitRuntime(ctx, "target:stub", "run:separate"); admitErr != nil {
		t.Fatal(admitErr)
	}
	state, err := another.LoadSnapshotState(ctx)
	if err != nil || state.Revision != 0 {
		t.Fatalf("independent namespace = %d, %v, want 0, nil", state.Revision, err)
	}
}

func TestPostgreSQLRefusesUninitializedAndForeignSchemas(t *testing.T) {
	ctx := t.Context()
	config := postgresConfig(t)
	registry, err := NewPostgreSQL(config, fixturePassword)
	expectStoreError(t, err, nil)
	lease, err := registry.Acquire(ctx, ledgerTestTarget)
	expectStoreError(t, err, nil)
	expectStoreError(t, registry.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), errUnsupportedFormat)
	expectStoreError(t, lease.Close(), nil)
	expectStoreError(t, registry.Close(), nil)

	conn, table := postgresCatalogFixture(t, config)
	if _, err := conn.connection.ExecContext(ctx, newLedgerTable(table, "BYTEA")); err != nil {
		t.Fatal(err)
	}
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), errCorruptStore)
	if _, err := conn.connection.ExecContext(ctx, "DROP TABLE "+table); err != nil {
		t.Fatal(err)
	}
	legacyTable := `"` + config.Namespace + `"."raes_ledger_metadata"`
	if _, err := conn.connection.ExecContext(ctx, "CREATE TABLE "+legacyTable+" (id INTEGER)"); err != nil {
		t.Fatal(err)
	}
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), errUnsupportedFormat)
}

func TestPostgreSQLCatalogRequiresTheConfiguredSchema(t *testing.T) {
	ctx := t.Context()
	initialized := postgresConfig(t)
	store := postgresFixture(t, initialized)
	expectStoreError(t, store.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	expectStoreError(t, store.AppendAudit(ctx, ledgerTestAudit()), nil)

	configured := postgresConfig(t)
	conn, _ := postgresCatalogFixture(t, configured)
	_, backend, err := newPostgreSQL(configured, fixturePassword)
	expectStoreError(t, err, nil)
	expectStoreError(t, backend.validate(ctx, conn.connection), errUnsupportedFormat)

	fixtureTable := `"` + initialized.Namespace + `"."` + ledgerTable + `"`
	_, err = conn.connection.ExecContext(ctx, "CREATE TEMP TABLE "+ledgerTable+" (LIKE "+fixtureTable+" INCLUDING ALL)")
	expectStoreError(t, err, nil)
	expectStoreError(t, backend.validate(ctx, conn.connection), errUnsupportedFormat)
}

func postgresCatalogFixture(t *testing.T, config PostgreSQLConfig) (*sqlStore, string) {
	t.Helper()
	_, backend, err := newPostgreSQL(config, fixturePassword)
	expectStoreError(t, err, nil)
	conn, err := backend.open(t.Context())
	expectStoreError(t, err, nil)
	t.Cleanup(func() {
		removePostgresFixture(t, config)
		expectStoreError(t, conn.close(), nil)
	})
	if _, err := conn.connection.ExecContext(t.Context(), `CREATE SCHEMA "`+config.Namespace+`"`); err != nil {
		t.Fatal(err)
	}
	return conn, `"` + config.Namespace + `"."` + ledgerTable + `"`
}

func TestPostgreSQLRefusesWritesAfterTheSessionReleasesOwnership(t *testing.T) {
	ctx := t.Context()
	config := postgresConfig(t)
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), nil)
	// An initialized and unowned store can be initialized again without changing its catalog.
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), nil)
	t.Cleanup(func() { removePostgresFixture(t, config) })
	store, err := NewPostgreSQL(config, fixturePassword)
	expectStoreError(t, err, nil)
	registry, ok := store.(*durableLedger)
	if !ok {
		t.Fatal("PostgreSQL constructor did not expose a durable ledger")
	}
	lease, err := registry.Acquire(ctx, ledgerTestTarget)
	expectStoreError(t, err, nil)
	t.Cleanup(func() { expectStoreError(t, errors.Join(registry.Close(), lease.Close()), nil) })
	expectStoreError(t, registry.AdmitRuntime(ctx, ledgerTestTarget, ledgerTestRun), nil)
	engine, ok := registry.engine.(*sqlStore)
	if !ok {
		t.Fatal("PostgreSQL admission did not expose a SQL transaction session")
	}
	if _, err := engine.connection.ExecContext(ctx, "SELECT pg_catalog.pg_advisory_unlock_all()"); err != nil {
		t.Fatal(err)
	}
	expectStoreError(t, lease.AssertOwner(), errOwnerLost)
	expectStoreError(t, registry.AppendAudit(ctx, ledgerTestAudit()), errOwnerLost)
}

func TestPostgreSQLOpenPreservesCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	config := PostgreSQLConfig{Host: "127.0.0.1", Database: "fixture", User: "fixture", TLSMode: "disable"}
	_, backend, err := newPostgreSQL(config, fixturePassword)
	expectStoreError(t, err, nil)
	_, err = backend.acquire(ctx)
	expectStoreError(t, err, context.Canceled)
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), context.Canceled)
	config.Host = ""
	expectStoreError(t, InitializePostgreSQL(ctx, config, fixturePassword), errInvalidPostgres)
}

func postgresConfig(t *testing.T) PostgreSQLConfig {
	t.Helper()
	host := os.Getenv("RAES_TEST_PG_HOST")
	if host == "" {
		t.Skip("requires the CI PostgreSQL fixture")
	}
	return PostgreSQLConfig{Host: host, Database: "rae_ledger", User: "rae_ledger", Namespace: "go_contract_" + strings.ToLower(rand.Text()), TLSMode: "disable"}
}

//nolint:ireturn // Each fixture returns the same provider contract.
func postgresFixture(t *testing.T, config PostgreSQLConfig) DurableStore {
	t.Helper()
	if err := InitializePostgreSQL(t.Context(), config, fixturePassword); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { removePostgresFixture(t, config) })
	return openPostgresFixture(t, config)
}

func openPostgresFixture(t *testing.T, config PostgreSQLConfig) *durableLedger {
	t.Helper()
	opened, err := NewPostgreSQL(config, fixturePassword)
	if err != nil {
		t.Fatal(err)
	}
	store, ok := opened.(*durableLedger)
	if !ok {
		t.Fatal("PostgreSQL constructor did not expose a durable ledger")
	}
	lease, err := store.Acquire(t.Context(), "target:stub")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := lease.Close(); err != nil {
			t.Error(err)
		}
	})
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Error(err)
		}
	})
	return store
}

func removePostgresFixture(t *testing.T, config PostgreSQLConfig) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), defaultStoreTimeout)
	defer cancel()
	_, backend, err := newPostgreSQL(config, fixturePassword)
	if err != nil {
		t.Error(err)
		return
	}
	conn, err := backend.open(ctx)
	if err != nil {
		t.Error(err)
		return
	}
	defer func() {
		if err := conn.close(); err != nil {
			t.Error(err)
		}
	}()
	if _, err := conn.connection.ExecContext(ctx, `DROP SCHEMA "`+config.Namespace+`" CASCADE`); err != nil {
		t.Error(err)
	}
}

func TestPostgreSQLRequiresAuthenticatedRemoteServer(t *testing.T) {
	for _, host := range []string{"ledger.example", "localhost", "192.0.2.10", "2001:db8::1", "127.0.0.1,ledger.example"} {
		t.Run(host, func(t *testing.T) {
			testPostgresConnectionModes(t, host, false)
		})
	}
	for _, host := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "/run/postgresql"} {
		t.Run(host, func(t *testing.T) {
			testPostgresConnectionModes(t, host, true)
		})
	}
}

func testPostgresConnectionModes(t *testing.T, host string, local bool) {
	t.Helper()
	for _, mode := range []string{"verify-full", "verify-ca", "require", "disable"} {
		config := PostgreSQLConfig{Host: host, Database: "ledger", User: "ledger", TLSMode: mode}
		_, err := NewPostgreSQL(config, "")
		if local || mode == "verify-full" {
			if err != nil {
				t.Fatalf("configuration for %s with %s = %v, want admission", host, mode, err)
			}
		} else if !errors.Is(err, errInvalidPostgres) {
			t.Fatalf("configuration for %s with %s = %v, want refusal", host, mode, err)
		}
	}
}
