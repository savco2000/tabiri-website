package database_test

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"website.tabirianalytics.com/internal/database"
	"website.tabirianalytics.com/internal/database/dbtest"
	sqlc "website.tabirianalytics.com/internal/database/sqlc"
)

func openMigrated(t *testing.T) *sql.DB {
	t.Helper()
	db := dbtest.Open(t)
	if err := database.ApplySchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func TestApplySchemaCreatesLeadSubmissionsTable(t *testing.T) {
	db := openMigrated(t)

	rows, err := db.Query(`
		SELECT column_name
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND table_name = 'lead_submissions'
	`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns := make(map[string]bool)
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{
		"submission_type",
		"email",
		"consent_given",
		"consent_recorded_date",
		"submitted_date",
		"next_attempt_date",
		"last_attempt_date",
		"synced_date",
		"sync_status",
		"sync_attempts",
		"hubspot_contact_id",
	} {
		if !columns[name] {
			t.Errorf("missing lead_submissions column %q", name)
		}
	}

	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM lead_submissions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("got %d lead submissions after migration, want 0", count)
	}
}

func TestLeadSubmissionsQueueDefaultsAndConstraints(t *testing.T) {
	db := openMigrated(t)

	_, err := db.Exec(`
		INSERT INTO lead_submissions (submission_type, email)
		VALUES ('commercial_lead', 'lead@example.com')
	`)
	if err != nil {
		t.Fatal(err)
	}

	var syncStatus string
	var syncAttempts int
	var consentGiven bool
	var submittedDate time.Time
	if err := db.QueryRow(`
		SELECT sync_status, sync_attempts, consent_given, submitted_date
		FROM lead_submissions
	`).Scan(&syncStatus, &syncAttempts, &consentGiven, &submittedDate); err != nil {
		t.Fatal(err)
	}
	if syncStatus != "pending" || syncAttempts != 0 || consentGiven || submittedDate.IsZero() {
		t.Fatalf(
			"unexpected queue defaults: sync_status=%q sync_attempts=%d consent_given=%t submitted_date=%v",
			syncStatus,
			syncAttempts,
			consentGiven,
			submittedDate,
		)
	}

	if _, err := db.Exec(`
		INSERT INTO lead_submissions (submission_type, email)
		VALUES ('unknown', 'invalid@example.com')
	`); err == nil {
		t.Fatal("expected invalid submission_type to violate the schema constraint")
	}
	if _, err := db.Exec(`
		INSERT INTO lead_submissions (submission_type, email, spam_status)
		VALUES ('commercial_lead', 'invalid@example.com', 'unknown')
	`); err == nil {
		t.Fatal("expected invalid spam_status to violate the schema constraint")
	}
}

func TestApplySchemaRecordsMigrationsIdempotently(t *testing.T) {
	db := dbtest.Open(t)

	for range 2 {
		if err := database.ApplySchema(t.Context(), db); err != nil {
			t.Fatal(err)
		}
	}

	var first int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&first); err != nil {
		t.Fatal(err)
	}
	if err := database.ApplySchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	var second int
	if err := db.QueryRow("SELECT COUNT(*) FROM schema_migrations").Scan(&second); err != nil {
		t.Fatal(err)
	}
	if first == 0 || first != second {
		t.Fatalf("migration records changed between runs: first=%d second=%d", first, second)
	}
}

func TestClaimLeadSubmissionHonorsRetryAndStaleWindows(t *testing.T) {
	db := openMigrated(t)
	queries := sqlc.New(db)
	ctx := context.Background()

	if _, err := db.Exec(`
		INSERT INTO lead_submissions (submission_type, email)
		VALUES ('commercial_lead', 'queue@example.com')
	`); err != nil {
		t.Fatal(err)
	}

	claimed, err := queries.ClaimLeadSubmission(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if claimed.SyncStatus != "processing" || claimed.SyncAttempts != 1 {
		t.Fatalf(
			"unexpected claim state: sync_status=%q sync_attempts=%d",
			claimed.SyncStatus,
			claimed.SyncAttempts,
		)
	}

	// A freshly claimed row must not be claimable again.
	if _, err := queries.ClaimLeadSubmission(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("claiming a processing row: got err=%v, want sql.ErrNoRows", err)
	}

	// A claim stuck in processing for more than five minutes is recovered.
	if _, err := db.Exec(`
		UPDATE lead_submissions
		SET last_attempt_date = now() - interval '6 minutes'
	`); err != nil {
		t.Fatal(err)
	}
	reclaimed, err := queries.ClaimLeadSubmission(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if reclaimed.ID != claimed.ID || reclaimed.SyncAttempts != 2 {
		t.Fatalf(
			"unexpected stale reclaim: id=%d sync_attempts=%d",
			reclaimed.ID,
			reclaimed.SyncAttempts,
		)
	}

	// A failed row waits for its scheduled retry time.
	if _, err := queries.MarkLeadSubmissionFailed(ctx, sqlc.MarkLeadSubmissionFailedParams{
		NextAttemptDate: sql.NullTime{Time: time.Now().UTC().Add(time.Hour), Valid: true},
		LastSyncError:   "temporary outage",
		ID:              reclaimed.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := queries.ClaimLeadSubmission(ctx); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("claiming before the retry window: got err=%v, want sql.ErrNoRows", err)
	}
	if _, err := db.Exec(`
		UPDATE lead_submissions SET next_attempt_date = now() - interval '1 second'
	`); err != nil {
		t.Fatal(err)
	}
	retried, err := queries.ClaimLeadSubmission(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if retried.ID != reclaimed.ID || retried.SyncAttempts != 3 {
		t.Fatalf("unexpected retry claim: id=%d sync_attempts=%d", retried.ID, retried.SyncAttempts)
	}
}
