resource "google_secret_manager_secret" "turnstile_secret_key" {
  secret_id = "tabiri-turnstile-secret"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret" "form_hmac_key" {
  secret_id = "tabiri-form-hmac-key"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret" "hubspot_service_key" {
  secret_id = "tabiri-hubspot-private-app-token"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}
