package main

import (
	"context"
	"database/sql"
	"html/template"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"website.tabirianalytics.com/internal/database"
	sqlc "website.tabirianalytics.com/internal/database/sqlc"
)

func TestContactTemplateParses(t *testing.T) {
	t.Chdir("../..")
	_, err := template.ParseFiles(
		"./ui/html/base.tmpl",
		"./ui/html/partials/nav.tmpl",
		"./ui/html/pages/contact.tmpl",
		"./ui/html/partials/footer.tmpl",
	)
	if err != nil {
		t.Fatal(err)
	}
}

func TestContactSubmitPersistsSubmission(t *testing.T) {
	app, db := newTestApplication(t)

	form := url.Values{
		"full_name":           {"Jane Doe"},
		"corporate_email":     {"jane@example.com"},
		"workflow_bottleneck": {"Manual invoice reconciliation"},
	}
	response := submitForm(app, "/contact", form)

	if response.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusSeeOther)
	}
	if location := response.Header().Get("Location"); location != "/contact?submitted=true" {
		t.Fatalf("got redirect %q, want %q", location, "/contact?submitted=true")
	}

	var submissionType, fullName, email, bottleneck string
	var spamStatus, spamReasons, leadStatus, verifiedAt, syncStatus string
	err := db.QueryRow(`
		SELECT submission_type, full_name, email, workflow_bottleneck,
		       spam_status, spam_reasons, lead_status, turnstile_verified_at, sync_status
		FROM lead_submissions
	`).Scan(
		&submissionType,
		&fullName,
		&email,
		&bottleneck,
		&spamStatus,
		&spamReasons,
		&leadStatus,
		&verifiedAt,
		&syncStatus,
	)
	if err != nil {
		t.Fatal(err)
	}
	if submissionType != "commercial_lead" ||
		fullName != "Jane Doe" ||
		email != "jane@example.com" ||
		bottleneck != "Manual invoice reconciliation" {
		t.Fatalf("stored unexpected submission: %q, %q, %q", fullName, email, bottleneck)
	}
	if spamStatus != "accepted" ||
		spamReasons != "[]" ||
		leadStatus != "new" ||
		verifiedAt == "" ||
		syncStatus != "pending" {
		t.Fatalf(
			"stored unexpected lead state: %q, %q, %q, %q, %q",
			spamStatus,
			spamReasons,
			leadStatus,
			verifiedAt,
			syncStatus,
		)
	}
	assertSubmissionCount(t, db, "contact_submissions", 0)
}

func TestAssessmentContactSubmitPersistsAttribution(t *testing.T) {
	app, db := newTestApplication(t)
	answers := `{"frequency":{"score":2,"label":"Daily or continuously"},"consistency":{"score":2,"label":"Clear rules and standard steps"},"systems":{"score":2,"label":"In connected business software"},"impact":{"score":2,"label":"Backlogs, errors, or lost capacity"},"oversight":{"score":1,"label":"An owner could be assigned"}}`
	form := url.Values{
		"full_name":           {"Jane Doe"},
		"corporate_email":     {"jane@example.com"},
		"workflow_bottleneck": {"Monthly invoice reconciliation"},
		"workflow_name":       {"Monthly invoice reconciliation"},
		"assessment_result":   {"strong"},
		"assessment_score":    {"9"},
		"assessment_answers":  {answers},
		"utm_source":          {"email_signature"},
		"utm_medium":          {"employee_email"},
		"utm_campaign":        {"automation_readiness"},
		"utm_content":         {"victor"},
		"referrer":            {"https://mail.example.com/"},
	}
	response := submitForm(app, "/contact", form)

	if response.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusSeeOther)
	}
	if location := response.Header().Get("Location"); location != "/contact?submitted=true&lead_source=automation-assessment" {
		t.Fatalf("got redirect %q", location)
	}

	var workflowName, result, score, storedAnswers, source, medium, campaign, content, referrer string
	err := db.QueryRow(`
			SELECT workflow_name, assessment_result, assessment_score, assessment_answers,
			       utm_source, utm_medium, utm_campaign, utm_content, referrer
			FROM lead_submissions
		`).Scan(&workflowName, &result, &score, &storedAnswers, &source, &medium, &campaign, &content, &referrer)
	if err != nil {
		t.Fatal(err)
	}
	if workflowName != "Monthly invoice reconciliation" || result != "strong" || score != "9" ||
		storedAnswers != answers || source != "email_signature" || medium != "employee_email" ||
		campaign != "automation_readiness" || content != "victor" ||
		referrer != "https://mail.example.com/" {
		t.Fatalf("stored unexpected assessment attribution")
	}
}

func TestAssessmentContactSubmitRejectsMalformedContext(t *testing.T) {
	app, db := newTestApplication(t)
	form := url.Values{
		"full_name":           {"Jane Doe"},
		"corporate_email":     {"jane@example.com"},
		"workflow_bottleneck": {"Invoice reconciliation"},
		"assessment_result":   {"strong"},
		"assessment_score":    {"99"},
		"assessment_answers":  {`{"frequency":{"score":2,"label":"Daily"}}`},
	}
	response := submitForm(app, "/contact", form)

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM lead_submissions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stored %d malformed submissions, want 0", count)
	}
}

func TestAssessmentContactSubmitRejectsMismatchedResult(t *testing.T) {
	app, db := newTestApplication(t)
	answers := `{"frequency":{"score":0,"label":"Monthly"},"consistency":{"score":0,"label":"Unique"},"systems":{"score":0,"label":"Offline"},"impact":{"score":0,"label":"Low"},"oversight":{"score":0,"label":"No owner"}}`
	form := url.Values{
		"full_name":           {"Jane Doe"},
		"corporate_email":     {"jane@example.com"},
		"workflow_bottleneck": {"Invoice reconciliation"},
		"assessment_result":   {"strong"},
		"assessment_score":    {"0"},
		"assessment_answers":  {answers},
	}
	response := submitForm(app, "/contact", form)

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM lead_submissions").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("stored %d mismatched submissions, want 0", count)
	}
}

func TestContactPrefillsAssessmentContext(t *testing.T) {
	app, _ := newTestApplication(t)
	answers := `{"frequency":{"score":2,"label":"Daily"},"consistency":{"score":2,"label":"Standard"},"systems":{"score":2,"label":"Connected"},"impact":{"score":2,"label":"High"},"oversight":{"score":1,"label":"Assigned"}}`
	query := url.Values{
		"workflow_name":      {"Invoice reconciliation"},
		"assessment_result":  {"strong"},
		"assessment_score":   {"9"},
		"assessment_answers": {answers},
		"utm_source":         {"linkedin"},
	}
	request := httptest.NewRequest(http.MethodGet, "/contact?"+query.Encode(), nil)
	response := httptest.NewRecorder()

	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	for _, expected := range []string{
		"Discuss Your Automation Assessment",
		"Invoice reconciliation",
		`name="utm_source" type="hidden" value="linkedin"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("response does not contain %q", expected)
		}
	}
}

func TestRapidExposureTriageContactPath(t *testing.T) {
	app, db := newTestApplication(t)
	query := url.Values{"workflow_name": {rapidExposureTriageWorkflowName}}
	request := httptest.NewRequest(http.MethodGet, "/contact?"+query.Encode(), nil)
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	for _, expected := range []string{
		"Discuss Rapid Exposure Triage",
		"Organization and security question",
		"no testing begins from this form submission",
		"Do not include credentials or sensitive data.",
	} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Errorf("contact form does not contain %q", expected)
		}
	}

	form := url.Values{
		"full_name":           {"Jane Doe"},
		"corporate_email":     {"jane@example.com"},
		"workflow_name":       {rapidExposureTriageWorkflowName},
		"workflow_bottleneck": {"Example Corp; question about a recent security advisory"},
	}
	submissionResponse := submitForm(app, "/contact", form)
	if submissionResponse.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d", submissionResponse.Code, http.StatusSeeOther)
	}
	wantLocation := "/contact?submitted=true&lead_source=rapid-exposure-triage"
	if got := submissionResponse.Header().Get("Location"); got != wantLocation {
		t.Fatalf("got redirect %q, want %q", got, wantLocation)
	}

	var workflowName, inquiry string
	if err := db.QueryRow(
		"SELECT workflow_name, workflow_bottleneck FROM lead_submissions",
	).Scan(&workflowName, &inquiry); err != nil {
		t.Fatal(err)
	}
	if workflowName != rapidExposureTriageWorkflowName ||
		inquiry != "Example Corp; question about a recent security advisory" {
		t.Fatalf("stored unexpected triage inquiry: %q, %q", workflowName, inquiry)
	}

	successRequest := httptest.NewRequest(http.MethodGet, wantLocation, nil)
	for _, cookie := range submissionResponse.Result().Cookies() {
		successRequest.AddCookie(cookie)
	}
	successResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(successResponse, successRequest)
	if successResponse.Code != http.StatusOK {
		t.Fatalf("got success-page status %d, want %d", successResponse.Code, http.StatusOK)
	}
	for _, expected := range []string{
		"Before any testing, we confirm your authority, written scope, permitted checks, and timing.",
		"Your inquiry does not authorize or initiate testing.",
		`data-analytics-conversion="generate_lead"`,
		`data-analytics-lead-source="rapid-exposure-triage"`,
		`data-analytics-lead-type="rapid_exposure_triage"`,
	} {
		if !strings.Contains(successResponse.Body.String(), expected) {
			t.Errorf("triage success page does not contain %q", expected)
		}
	}
}

func TestPenetrationTestingPagePromotesRapidExposureTriage(t *testing.T) {
	app, _ := newTestApplication(t)
	request := httptest.NewRequest(http.MethodGet, "/penetration-testing", nil)
	response := httptest.NewRecorder()
	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	for _, expected := range []string{
		"Rapid Exposure Triage",
		`data-analytics-service-inquiry="rapid_exposure_triage"`,
		"href=\"/rapid-exposure-triage\"",
	} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Errorf("penetration testing page does not contain %q", expected)
		}
	}
}

func TestRapidExposureTriagePageExplainsAuthorizationAndNextSteps(t *testing.T) {
	app, _ := newTestApplication(t)
	response := getPage(app, "/rapid-exposure-triage")
	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	imageResponse := getPage(app, "/static/images/rapid-exposure-triage-social.jpg")
	if imageResponse.Code != http.StatusOK {
		t.Fatalf("social image got status %d, want %d", imageResponse.Code, http.StatusOK)
	}
	if got := imageResponse.Header().Get("Content-Type"); got != "image/jpeg" {
		t.Errorf("social image content type = %q, want image/jpeg", got)
	}
	if _, err := jpeg.DecodeConfig(imageResponse.Body); err != nil {
		t.Errorf("social image is not a valid JPEG: %v", err)
	}
	for _, expected := range []string{
		"Rapid Exposure",
		"When vulnerability research moves faster, response needs to keep pace.",
		"Tabiri uses AI-assisted workflows to turn relevant advisories into focused, authorized checks",
		"written authorization",
		`material-symbols-outlined">description</span>`,
		`<meta property="og:image" content="https://tabirianalytics.com/static/images/rapid-exposure-triage-social.jpg">`,
		`<meta name="twitter:image" content="https://tabirianalytics.com/static/images/rapid-exposure-triage-social.jpg">`,
		`src="/static/images/rapid-exposure-triage-social.avif"`,
		"A matching business email and web domain can help verify a relationship, but it does not establish permission to test.",
		"An inquiry does not begin testing or grant permission to test.",
		"href=\"/contact?workflow_name=rapid-exposure-triage\"",
		"href=\"/blog/how-tabiris-ai-agent-triaged-php2shell-safely-in-less-than-20-minutes\"",
		"href=\"/blog/one-brotli-error-five-leads-how-tabirids-ai-agent-traced-node2shell-risk\"",
		"href=\"/penetration-testing\"",
		"href=\"/managed-cybersecurity-services\"",
		"href=\"/operational-assessment\"",
		"href=\"/cybersecurity-insurance\"",
		"Explore Tabiri's <strong>Penetration Testing</strong> service",
		"Explore Tabiri's <strong>Managed Cybersecurity Services</strong>",
		"Explore Tabiri's <strong>Operational Assessment</strong>",
		"Explore Tabiri's <strong>Cybersecurity Insurance</strong> service",
	} {
		if !strings.Contains(response.Body.String(), expected) {
			t.Errorf("triage page does not contain %q", expected)
		}
	}
	if strings.Contains(response.Body.String(), `material-symbols-outlined">contract</span>`) {
		t.Error("triage page contains the unsupported contract icon")
	}
}

func TestContactSuccessRequiresRecentSubmission(t *testing.T) {
	app, _ := newTestApplication(t)
	location := "/contact?submitted=true"

	directRequest := httptest.NewRequest(http.MethodGet, location, nil)
	directResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(directResponse, directRequest)

	if directResponse.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", directResponse.Code, http.StatusOK)
	}
	if body := directResponse.Body.String(); !strings.Contains(body, `<form action="/contact"`) {
		t.Fatal("direct success URL must render the contact form")
	} else if strings.Contains(body, "Thank you for contacting us") {
		t.Fatal("direct success URL must not show the acknowledgement")
	}
	if strings.Contains(directResponse.Body.String(), "data-analytics-conversion") {
		t.Error("unverified success URL must not include a conversion marker")
	}

	submission := submitForm(app, "/contact", validContactValues())
	cookies := submission.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != conversionCookieName {
		t.Fatalf("unexpected conversion cookies: %#v", cookies)
	}
	location = submission.Header().Get("Location")
	redirectRequest := httptest.NewRequest(http.MethodGet, location, nil)
	redirectRequest.AddCookie(cookies[0])
	redirectResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(redirectResponse, redirectRequest)

	if redirectResponse.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", redirectResponse.Code, http.StatusOK)
	}
	body := redirectResponse.Body.String()
	for _, expected := range []string{
		"Thank you for contacting us",
		"What Happens Next",
		"We review your workflow bottleneck and current operating constraints.",
		"We recommend the right digital associate or automation pathway.",
		"We scope a secure deployment plan tailored to your environment.",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("response does not contain %q", expected)
		}
	}
	if got := strings.Count(body, "What Happens Next"); got != 1 {
		t.Errorf("What Happens Next appears %d times, want 1", got)
	}
	if !strings.Contains(body, `data-analytics-conversion="generate_lead"`) {
		t.Error("successful inquiry must include the conversion marker")
	}

	refreshRequest := httptest.NewRequest(http.MethodGet, location, nil)
	refreshResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(refreshResponse, refreshRequest)
	if strings.Contains(refreshResponse.Body.String(), "Thank you for contacting us") {
		t.Error("refreshing after consuming the success signal must show the form")
	}
}

func TestPartnerContactSuccessRequiresRecentSubmission(t *testing.T) {
	app, _ := newTestApplication(t)
	location := "/partner-contact?submitted=true"

	directRequest := httptest.NewRequest(http.MethodGet, location, nil)
	directResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(directResponse, directRequest)

	if directResponse.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", directResponse.Code, http.StatusOK)
	}
	if body := directResponse.Body.String(); !strings.Contains(body, `<form action="/partner-contact"`) {
		t.Fatal("direct success URL must render the partner contact form")
	} else if strings.Contains(body, "Thank you for applying") {
		t.Fatal("direct success URL must not show the acknowledgement")
	}

	submission := submitForm(app, "/partner-contact", url.Values{
		"agency_name":         {"Example Partners"},
		"corporate_email":     {"partner@example.com"},
		"client_volume":       {"11-50"},
		"primary_vertical":    {"Healthcare"},
		"delivery_constraint": {"Limited implementation capacity"},
	})
	cookies := submission.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != conversionCookieName {
		t.Fatalf("unexpected conversion cookies: %#v", cookies)
	}
	location = submission.Header().Get("Location")
	redirectRequest := httptest.NewRequest(http.MethodGet, location, nil)
	redirectRequest.AddCookie(cookies[0])
	redirectResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(redirectResponse, redirectRequest)

	if redirectResponse.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", redirectResponse.Code, http.StatusOK)
	}
	body := redirectResponse.Body.String()
	for _, expected := range []string{
		"Thank you for applying",
		"Review Timeline",
		"Partner fit assessment",
		"Architecture workshop",
		"Pilot rollout plan",
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("response does not contain %q", expected)
		}
	}
	if got := strings.Count(body, "Review Timeline"); got != 1 {
		t.Errorf("Review Timeline appears %d times, want 1", got)
	}
	if !strings.Contains(body, `data-analytics-conversion="generate_lead"`) {
		t.Error("successful application must include the conversion marker")
	}

	refreshRequest := httptest.NewRequest(http.MethodGet, location, nil)
	refreshResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(refreshResponse, refreshRequest)
	if strings.Contains(refreshResponse.Body.String(), "Thank you for applying") {
		t.Error("refreshing after consuming the success signal must show the form")
	}
}

func TestPartnerContactSubmitPersistsSubmission(t *testing.T) {
	app, db := newTestApplication(t)

	form := url.Values{
		"agency_name":         {"Example Partners"},
		"corporate_email":     {"partner@example.com"},
		"client_volume":       {"11-50"},
		"primary_vertical":    {"Healthcare"},
		"delivery_constraint": {"Limited implementation capacity"},
	}
	response := submitForm(app, "/partner-contact", form)

	if response.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusSeeOther)
	}
	if location := response.Header().Get("Location"); location != "/partner-contact?submitted=true" {
		t.Fatalf("got redirect %q, want %q", location, "/partner-contact?submitted=true")
	}

	var submissionType, agencyName, email, clientVolume, primaryVertical, deliveryConstraint string
	var spamStatus, spamReasons, leadStatus, verifiedAt string
	err := db.QueryRow(`
		SELECT submission_type, agency_name, email, client_volume, primary_vertical, delivery_constraint,
		       spam_status, spam_reasons, lead_status, turnstile_verified_at
		FROM lead_submissions
	`).Scan(
		&submissionType,
		&agencyName,
		&email,
		&clientVolume,
		&primaryVertical,
		&deliveryConstraint,
		&spamStatus,
		&spamReasons,
		&leadStatus,
		&verifiedAt,
	)
	if err != nil {
		t.Fatal(err)
	}
	if submissionType != "partner" ||
		agencyName != "Example Partners" ||
		email != "partner@example.com" ||
		clientVolume != "11-50" ||
		primaryVertical != "Healthcare" ||
		deliveryConstraint != "Limited implementation capacity" {
		t.Fatalf(
			"stored unexpected submission: %q, %q, %q, %q, %q",
			agencyName,
			email,
			clientVolume,
			primaryVertical,
			deliveryConstraint,
		)
	}
	if spamStatus != "accepted" || spamReasons != "[]" || leadStatus != "new" || verifiedAt == "" {
		t.Fatalf(
			"stored unexpected lead screening state: %q, %q, %q, %q",
			spamStatus,
			spamReasons,
			leadStatus,
			verifiedAt,
		)
	}
	assertSubmissionCount(t, db, "partner_contact_submissions", 0)
}

func TestNewsletterSubmitPersistsSubscription(t *testing.T) {
	app, db := newTestApplication(t)

	form := url.Values{
		"first_name": {"Jane"},
		"email":      {"jane@example.com"},
		"consent":    {"on"},
	}

	response := submitForm(app, "/newsletter", form)

	if response.Code != http.StatusSeeOther {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusSeeOther)
	}
	if location := response.Header().Get("Location"); location != "/newsletter?submitted=true" {
		t.Fatalf("got redirect %q, want %q", location, "/newsletter?submitted=true")
	}

	var submissionType, firstName, email, consentRecordedDate string
	var spamStatus, spamReasons, leadStatus, verifiedAt string
	var consentGiven int
	err := db.QueryRow(`
		SELECT submission_type, first_name, email, consent_given, consent_recorded_date,
		       spam_status, spam_reasons, lead_status, turnstile_verified_at
		FROM lead_submissions
	`).Scan(
		&submissionType,
		&firstName,
		&email,
		&consentGiven,
		&consentRecordedDate,
		&spamStatus,
		&spamReasons,
		&leadStatus,
		&verifiedAt,
	)
	if err != nil {
		t.Fatal(err)
	}
	if submissionType != "newsletter" ||
		firstName != "Jane" ||
		email != "jane@example.com" ||
		consentGiven != 1 ||
		consentRecordedDate == "" {
		t.Fatalf("stored unexpected subscription: %q, %q, %d", firstName, email, consentGiven)
	}
	if spamStatus != "accepted" || spamReasons != "[]" || leadStatus != "new" || verifiedAt == "" {
		t.Fatalf(
			"stored unexpected lead screening state: %q, %q, %q, %q",
			spamStatus,
			spamReasons,
			leadStatus,
			verifiedAt,
		)
	}
	assertSubmissionCount(t, db, "newsletter_subscriptions", 0)
}

func TestSuccessfulSubmissionsRenderOneTimeConversionMarkers(t *testing.T) {
	tests := []struct {
		name       string
		target     string
		form       url.Values
		event      string
		leadType   string
		leadSource string
	}{
		{
			name:       "commercial contact",
			target:     "/contact",
			form:       validContactValues(),
			event:      "generate_lead",
			leadType:   "commercial_contact",
			leadSource: "direct",
		},
		{
			name:   "partner contact",
			target: "/partner-contact",
			form: url.Values{
				"agency_name":         {"Example Partners"},
				"corporate_email":     {"partner@example.com"},
				"client_volume":       {"11-50"},
				"primary_vertical":    {"Healthcare"},
				"delivery_constraint": {"Limited implementation capacity"},
			},
			event:      "generate_lead",
			leadType:   "partner_contact",
			leadSource: "partner",
		},
		{
			name:   "newsletter",
			target: "/newsletter",
			form: url.Values{
				"first_name": {"Jane"},
				"email":      {"jane@example.com"},
				"consent":    {"on"},
			},
			event:    "sign_up",
			leadType: "newsletter",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			app, _ := newTestApplication(t)
			submission := submitForm(app, test.target, test.form)
			result := submission.Result()
			cookies := result.Cookies()
			if len(cookies) != 1 || cookies[0].Name != conversionCookieName || !cookies[0].HttpOnly {
				t.Fatalf("unexpected conversion cookies: %#v", cookies)
			}

			request := httptest.NewRequest(http.MethodGet, result.Header.Get("Location"), nil)
			request.AddCookie(cookies[0])
			response := httptest.NewRecorder()
			app.routes().ServeHTTP(response, request)

			body := response.Body.String()
			for _, expected := range []string{
				`data-analytics-conversion="` + test.event + `"`,
				`data-analytics-lead-type="` + test.leadType + `"`,
			} {
				if !strings.Contains(body, expected) {
					t.Errorf("response does not contain %q", expected)
				}
			}
			if test.leadSource != "" && !strings.Contains(
				body,
				`data-analytics-lead-source="`+test.leadSource+`"`,
			) {
				t.Errorf("response does not contain lead source %q", test.leadSource)
			}

			refresh := httptest.NewRequest(http.MethodGet, result.Header.Get("Location"), nil)
			refreshedResponse := httptest.NewRecorder()
			app.routes().ServeHTTP(refreshedResponse, refresh)
			if strings.Contains(refreshedResponse.Body.String(), "data-analytics-conversion") {
				t.Error("refreshed success page must not repeat the conversion marker")
			}
		})
	}
}

func TestNewsletterSubmitRequiresConsent(t *testing.T) {
	app, db := newTestApplication(t)

	response := submitForm(app, "/newsletter", url.Values{
		"first_name": {"Jane"},
		"email":      {"jane@example.com"},
	})

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(response.Body.String(), "Agree to receive the newsletter before subscribing.") {
		t.Fatal("response does not contain consent validation error")
	}
	assertSubmissionCount(t, db, "lead_submissions", 0)
}

func TestContactSubmitRejectsHoneypotWithoutPersisting(t *testing.T) {
	app, db := newTestApplication(t)
	form := url.Values{
		"full_name":           {"Spam Bot"},
		"corporate_email":     {"spam@example.com"},
		"workflow_bottleneck": {"Buy now"},
		"website":             {"https://spam.example"},
	}
	response := submitForm(app, "/contact", form)

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	assertSubmissionCount(t, db, "lead_submissions", 0)
}

func TestPartnerContactSubmitRejectsTurnstileFailureWithoutPersisting(t *testing.T) {
	app, db := newTestApplication(t)
	app.turnstile = failingTurnstileVerifier{err: errTurnstileRejected}
	form := url.Values{
		"agency_name":         {"Spam Partners"},
		"corporate_email":     {"spam@example.com"},
		"client_volume":       {"11-50"},
		"primary_vertical":    {"Spam"},
		"delivery_constraint": {"Buy now"},
	}
	response := submitForm(app, "/partner-contact", form)

	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	assertSubmissionCount(t, db, "lead_submissions", 0)
}

func TestContactSubmitSurfacesTurnstileOutageWithoutPersisting(t *testing.T) {
	app, db := newTestApplication(t)
	app.turnstile = failingTurnstileVerifier{err: errTurnstileUnavailable}
	form := url.Values{
		"full_name":           {"Jane Doe"},
		"corporate_email":     {"jane@example.com"},
		"workflow_bottleneck": {"Manual invoice reconciliation"},
	}
	response := submitForm(app, "/contact", form)

	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusServiceUnavailable)
	}
	if !strings.Contains(response.Body.String(), verificationUnavailableMessage) {
		t.Fatalf("response does not contain verification outage message")
	}
	assertSubmissionCount(t, db, "lead_submissions", 0)
}

func TestContactPageIncludesProtectionFields(t *testing.T) {
	app, _ := newTestApplication(t)
	app.cfg.turnstileSecretKey = "test-secret-key"
	request := httptest.NewRequest(http.MethodGet, "/contact", nil)
	response := httptest.NewRecorder()

	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	for _, expected := range []string{
		`name="form_proof"`,
		`name="website"`,
		`class="form-honeypot" hidden`,
		`data-action="contact_submit"`,
		`data-sitekey="test-site-key"`,
		`https://challenges.cloudflare.com/turnstile/v0/api.js`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("response does not contain %q", expected)
		}
	}
	if strings.Contains(body, "test-secret-key") {
		t.Error("response contains the Turnstile secret")
	}
}

func TestPartnerContactPageIncludesProtectionFields(t *testing.T) {
	app, _ := newTestApplication(t)
	request := httptest.NewRequest(http.MethodGet, "/partner-contact", nil)
	response := httptest.NewRecorder()

	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	for _, expected := range []string{
		`name="form_proof"`,
		`name="website"`,
		`data-action="partner_contact_submit"`,
		`data-sitekey="test-site-key"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("response does not contain %q", expected)
		}
	}
}

func TestNewsletterPageIncludesProtectionFields(t *testing.T) {
	app, _ := newTestApplication(t)
	request := httptest.NewRequest(http.MethodGet, "/newsletter", nil)
	response := httptest.NewRecorder()

	app.routes().ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", response.Code, http.StatusOK)
	}
	body := response.Body.String()
	for _, expected := range []string{
		`action="/newsletter"`,
		`name="form_proof"`,
		`name="website"`,
		`data-action="newsletter_submit"`,
		`data-sitekey="test-site-key"`,
	} {
		if !strings.Contains(body, expected) {
			t.Errorf("response does not contain %q", expected)
		}
	}
}

func TestNewsletterSuccessRequiresRecentSubmission(t *testing.T) {
	app, _ := newTestApplication(t)
	location := "/newsletter?submitted=true"

	directRequest := httptest.NewRequest(http.MethodGet, location, nil)
	directResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(directResponse, directRequest)

	if directResponse.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", directResponse.Code, http.StatusOK)
	}
	if body := directResponse.Body.String(); !strings.Contains(body, `action="/newsletter"`) {
		t.Fatal("direct success URL must render the newsletter form")
	} else if strings.Contains(body, "Thank you for subscribing") {
		t.Fatal("direct success URL must not show the acknowledgement")
	}

	submission := submitForm(app, "/newsletter", url.Values{
		"first_name": {"Jane"},
		"email":      {"jane@example.com"},
		"consent":    {"on"},
	})
	cookies := submission.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != conversionCookieName {
		t.Fatalf("unexpected conversion cookies: %#v", cookies)
	}
	location = submission.Header().Get("Location")
	redirectRequest := httptest.NewRequest(http.MethodGet, location, nil)
	redirectRequest.AddCookie(cookies[0])
	redirectResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(redirectResponse, redirectRequest)

	if redirectResponse.Code != http.StatusOK {
		t.Fatalf("got status %d, want %d", redirectResponse.Code, http.StatusOK)
	}
	body := redirectResponse.Body.String()
	if !strings.Contains(body, "Thank you for subscribing") {
		t.Fatal("response does not contain subscription success message")
	}
	if strings.Contains(body, `action="/newsletter"`) {
		t.Fatal("response still contains newsletter form after submission")
	}
	if !strings.Contains(body, `data-analytics-conversion="sign_up"`) {
		t.Error("successful subscription must include the conversion marker")
	}

	refreshRequest := httptest.NewRequest(http.MethodGet, location, nil)
	refreshResponse := httptest.NewRecorder()
	app.routes().ServeHTTP(refreshResponse, refreshRequest)
	if !strings.Contains(refreshResponse.Body.String(), `action="/newsletter"`) {
		t.Error("refreshing after consuming the success signal must show the form")
	}
	if strings.Contains(refreshResponse.Body.String(), "Thank you for subscribing") {
		t.Error("refreshing after consuming the success signal must not show the acknowledgement")
	}
}

func TestContactFormValidation(t *testing.T) {
	form := ContactForm{Errors: make(map[string]string)}
	form.validate()

	for _, field := range []string{"full_name", "corporate_email", "workflow_bottleneck"} {
		if form.Errors[field] == "" {
			t.Errorf("expected validation error for %s", field)
		}
	}
}

func TestPartnerContactFormValidationRejectsUnknownVolume(t *testing.T) {
	form := PartnerContactForm{
		AgencyName:         "Example Partners",
		CorporateEmail:     "partner@example.com",
		ClientVolume:       "invalid",
		PrimaryVertical:    "Healthcare",
		DeliveryConstraint: "Limited implementation capacity",
		Errors:             make(map[string]string),
	}
	form.validate()

	if form.Errors["client_volume"] == "" {
		t.Fatal("expected validation error for client_volume")
	}
}

func newTestApplication(t *testing.T) (*application, *sql.DB) {
	t.Helper()
	t.Chdir("../..")

	db, err := database.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
	})

	if err := database.ApplySchema(t.Context(), db); err != nil {
		t.Fatal(err)
	}

	signer := newFormProofSigner([]byte("01234567890123456789012345678901"))
	signer.minAge = 0
	templates, err := newTemplateCache()
	if err != nil {
		t.Fatal(err)
	}
	telemetry, err := newTelemetry(t.Context(), &config{environment: "test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		telemetry.shutdown(context.Background())
	})
	return &application{
		logger:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		cfg:       &config{staticDir: "./ui/static", turnstileSiteKey: "test-site-key"},
		queries:   sqlc.New(db),
		turnstile: acceptingTurnstileVerifier{},
		formProof: signer,
		templates: templates,
		telemetry: telemetry,
		now:       time.Now,
	}, db
}

func submitForm(app *application, target string, form url.Values) *httptest.ResponseRecorder {
	formName := "contact"
	switch target {
	case "/partner-contact":
		formName = "partner_contact"
	case "/newsletter":
		formName = "newsletter"
	}
	proof, err := app.formProof.Create(formName)
	if err != nil {
		panic(err)
	}
	form.Set("form_proof", proof)
	form.Set("cf-turnstile-response", "test-token")
	request := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()

	app.routes().ServeHTTP(response, request)
	return response
}

type acceptingTurnstileVerifier struct{}

func (acceptingTurnstileVerifier) Verify(
	_ context.Context,
	_ string,
	action string,
) (turnstileVerification, error) {
	return turnstileVerification{
		Hostname:    "example.test",
		Action:      action,
		ChallengeAt: time.Now(),
	}, nil
}

type failingTurnstileVerifier struct {
	err error
}

func (v failingTurnstileVerifier) Verify(
	_ context.Context,
	_ string,
	_ string,
) (turnstileVerification, error) {
	return turnstileVerification{}, v.err
}

func assertSubmissionCount(t *testing.T, db *sql.DB, table string, want int) {
	t.Helper()
	var count int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != want {
		t.Fatalf("got %d submissions in %s, want %d", count, table, want)
	}
}
