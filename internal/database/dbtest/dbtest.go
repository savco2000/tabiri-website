// Package dbtest provides isolated PostgreSQL databases for tests. Each call
// to Open creates a dedicated schema on the server identified by
// TEST_DATABASE_URL and drops it when the test finishes, so parallel tests
// never observe each other's data.
package dbtest

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"strings"
	"testing"

	"website.tabirianalytics.com/internal/database"
)

// DefaultURL matches the local development/CI PostgreSQL provisioned for this
// repository. Override it with TEST_DATABASE_URL.
const DefaultURL = "postgres://tabiri:tabiri@localhost:5432/tabiri_test?sslmode=disable"

// Open returns a database handle bound to a fresh, uniquely named schema.
// The schema (and everything in it) is dropped during test cleanup. The
// returned handle has no tables; apply migrations with database.ApplySchema.
func Open(t testing.TB) *sql.DB {
	t.Helper()

	baseURL := os.Getenv("TEST_DATABASE_URL")
	if baseURL == "" {
		baseURL = DefaultURL
	}

	admin, err := database.Open(baseURL)
	if err != nil {
		t.Fatalf(
			"connect to test PostgreSQL at %s: %v\n"+
				"Run a local PostgreSQL with a tabiri_test database or set TEST_DATABASE_URL.",
			baseURL, err,
		)
	}
	t.Cleanup(func() {
		admin.Close()
	})

	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	schema := "test_" + hex.EncodeToString(suffix)

	if _, err := admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatalf("create test schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Errorf("drop test schema: %v", err)
		}
	})

	separator := "?"
	if strings.Contains(baseURL, "?") {
		separator = "&"
	}
	db, err := database.Open(fmt.Sprintf("%s%ssearch_path=%s", baseURL, separator, schema))
	if err != nil {
		t.Fatalf("connect to test schema: %v", err)
	}
	t.Cleanup(func() {
		db.Close()
	})

	return db
}
