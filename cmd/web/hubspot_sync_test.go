package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"google.golang.org/api/idtoken"
)

type fakeIDTokenValidator struct {
	payload  *idtoken.Payload
	err      error
	audience string
}

func (v *fakeIDTokenValidator) Validate(
	_ context.Context,
	_ string,
	audience string,
) (*idtoken.Payload, error) {
	v.audience = audience
	return v.payload, v.err
}

func postSyncTrigger(app *application, token string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPost, "/internal/hubspot-sync", nil)
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)
	return response
}

func TestHubSpotSyncTriggerReturnsNotFoundWhenDisabled(t *testing.T) {
	app, _ := newTestApplication(t)

	if response := postSyncTrigger(app, "any-token"); response.Code != http.StatusNotFound {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusNotFound)
	}
}

func TestHubSpotSyncTriggerRequiresValidToken(t *testing.T) {
	app, _ := newTestApplication(t)
	worker, _, _ := newTestHubSpotWorker(t)
	app.hubspotSync = worker
	app.cfg.environment = "production"
	app.cfg.hubspotSyncAudience = "https://tabiri-web.example.run.app/internal/hubspot-sync"
	app.cfg.hubspotSyncBudget = time.Second

	if response := postSyncTrigger(app, ""); response.Code != http.StatusForbidden {
		t.Fatalf("missing token: got status %d, want %d", response.Code, http.StatusForbidden)
	}

	app.syncTokenValidator = &fakeIDTokenValidator{err: context.DeadlineExceeded}
	if response := postSyncTrigger(app, "bad-token"); response.Code != http.StatusForbidden {
		t.Fatalf("invalid token: got status %d, want %d", response.Code, http.StatusForbidden)
	}
}

func TestHubSpotSyncTriggerRejectsWrongInvoker(t *testing.T) {
	app, _ := newTestApplication(t)
	worker, _, _ := newTestHubSpotWorker(t)
	app.hubspotSync = worker
	app.cfg.environment = "production"
	app.cfg.hubspotSyncAudience = "https://tabiri-web.example.run.app/internal/hubspot-sync"
	app.cfg.hubspotSyncInvoker = "scheduler@project.iam.gserviceaccount.com"
	app.cfg.hubspotSyncBudget = time.Second
	app.syncTokenValidator = &fakeIDTokenValidator{payload: &idtoken.Payload{
		Claims: map[string]any{
			"email":          "intruder@example.com",
			"email_verified": true,
		},
	}}

	if response := postSyncTrigger(app, "token"); response.Code != http.StatusForbidden {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusForbidden)
	}
}

func TestHubSpotSyncTriggerDrainsQueue(t *testing.T) {
	app, _ := newTestApplication(t)
	worker, db, synchronizer := newTestHubSpotWorker(t)
	synchronizer.contactID = "789"
	app.hubspotSync = worker
	app.cfg.environment = "production"
	app.cfg.hubspotSyncAudience = "https://tabiri-web.example.run.app/internal/hubspot-sync"
	app.cfg.hubspotSyncInvoker = "scheduler@project.iam.gserviceaccount.com"
	app.cfg.hubspotSyncBudget = 10 * time.Second
	validator := &fakeIDTokenValidator{payload: &idtoken.Payload{
		Claims: map[string]any{
			"email":          "scheduler@project.iam.gserviceaccount.com",
			"email_verified": true,
		},
	}}
	app.syncTokenValidator = validator

	submissionID := insertPendingSubmission(t, db, "commercial_lead", "queued@example.com")

	response := postSyncTrigger(app, "token")
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if validator.audience != app.cfg.hubspotSyncAudience {
		t.Fatalf("validated audience %q, want %q", validator.audience, app.cfg.hubspotSyncAudience)
	}

	var result map[string]int
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if result["processed"] != 1 {
		t.Fatalf("got %d processed, want 1", result["processed"])
	}

	var status, contactID string
	if err := db.QueryRow(
		`SELECT sync_status, hubspot_contact_id FROM lead_submissions WHERE id = $1`,
		submissionID,
	).Scan(&status, &contactID); err != nil {
		t.Fatal(err)
	}
	if status != "synced" || contactID != "789" {
		t.Fatalf("got status=%q contact=%q, want synced/789", status, contactID)
	}
}

func TestHubSpotSyncTriggerAllowsUnauthenticatedDevelopment(t *testing.T) {
	app, _ := newTestApplication(t)
	worker, _, _ := newTestHubSpotWorker(t)
	app.hubspotSync = worker
	app.cfg.environment = "development"
	app.cfg.hubspotSyncAudience = ""
	app.cfg.hubspotSyncBudget = time.Second

	response := postSyncTrigger(app, "")
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	if !strings.Contains(response.Body.String(), `"processed":0`) {
		t.Fatalf("unexpected body %q", response.Body.String())
	}
}
