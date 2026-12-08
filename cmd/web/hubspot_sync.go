package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"google.golang.org/api/idtoken"
)

// idTokenValidator abstracts Google ID-token validation so tests can inject
// a fake. *idtoken.Validator satisfies it.
type idTokenValidator interface {
	Validate(ctx context.Context, token, audience string) (*idtoken.Payload, error)
}

// hubspotSyncTrigger drains the HubSpot queue when Cloud Scheduler posts to
// /internal/hubspot-sync with an OIDC identity token. The endpoint fails
// closed: without a configured audience it only works in development, where
// unauthenticated local triggering is convenient.
func (app *application) hubspotSyncTrigger(w http.ResponseWriter, r *http.Request) {
	if app.hubspotSync == nil {
		http.NotFound(w, r)
		return
	}

	if err := app.authorizeSyncTrigger(r); err != nil {
		app.logger.WarnContext(
			r.Context(),
			"rejected HubSpot sync trigger",
			"event", "hubspot.sync.trigger.rejected",
			"error", err,
			"request_id", requestIDFromContext(r.Context()),
		)
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), app.cfg.hubspotSyncBudget)
	defer cancel()

	processed, err := app.hubspotSync.drain(ctx)
	if err != nil && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		app.logger.ErrorContext(
			r.Context(),
			"HubSpot sync trigger failed",
			"event", "hubspot.sync.trigger.failed",
			"processed", processed,
			"error", err,
		)
		http.Error(w, "sync failed", http.StatusInternalServerError)
		return
	}

	app.logger.InfoContext(
		r.Context(),
		"HubSpot sync trigger completed",
		"event", "hubspot.sync.trigger.completed",
		"processed", processed,
	)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]int{"processed": processed})
}

func (app *application) authorizeSyncTrigger(r *http.Request) error {
	if app.cfg.hubspotSyncAudience == "" {
		if app.cfg.environment == "development" {
			return nil
		}
		return errors.New("sync trigger audience is not configured")
	}
	if app.syncTokenValidator == nil {
		return errors.New("sync trigger token validator is not configured")
	}

	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(token) == "" {
		return errors.New("missing bearer token")
	}

	payload, err := app.syncTokenValidator.Validate(
		r.Context(),
		strings.TrimSpace(token),
		app.cfg.hubspotSyncAudience,
	)
	if err != nil {
		return err
	}

	if app.cfg.hubspotSyncInvoker != "" {
		email, _ := payload.Claims["email"].(string)
		verified, _ := payload.Claims["email_verified"].(bool)
		if !verified || email != app.cfg.hubspotSyncInvoker {
			return errors.New("token identity is not the configured invoker")
		}
	}
	return nil
}
