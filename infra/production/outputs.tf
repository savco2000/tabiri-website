output "application_backend_service" {
  description = "Backend service to attach to the existing URL map after cutover approval."
  value       = google_compute_backend_service.web.self_link
}

output "data_disk" {
  description = "Persistent disk that stores the SQLite database."
  value       = google_compute_disk.data.self_link
}

output "release_bucket" {
  description = "Private bucket for versioned application releases."
  value       = google_storage_bucket.releases.name
}

output "secret_names" {
  description = "Secret Manager containers that require versions before application deployment."
  value = {
    form_hmac_key        = google_secret_manager_secret.form_hmac_key.secret_id
    hubspot_service_key  = google_secret_manager_secret.hubspot_service_key.secret_id
    turnstile_secret_key = google_secret_manager_secret.turnstile_secret_key.secret_id
  }
}

output "existing_routing" {
  description = "Production edge resources managed by Terraform."
  value = {
    https_proxy = google_compute_target_https_proxy.production.self_link
    url_map     = google_compute_url_map.production.self_link
  }
}

output "artifact_registry_repository" {
  description = "Docker repository for website release images."
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.web.repository_id}"
}

output "cloud_sql_connection_name" {
  description = "Cloud SQL instance connection name for the /cloudsql socket."
  value       = google_sql_database_instance.web.connection_name
}

output "cloud_run_url" {
  description = "Deterministic Cloud Run service URL used for pre-cutover validation."
  value       = local.cloud_run_url
}

output "serverless_neg" {
  description = "Serverless NEG to attach to tabiri-web-backend at cutover."
  value       = local.cloud_run_deployed ? google_compute_region_network_endpoint_group.web[0].self_link : null
}
