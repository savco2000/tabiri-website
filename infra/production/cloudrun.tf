# Cloud Run + Cloud SQL platform (migration Phases 3-4).
#
# These resources run alongside the VM platform without receiving traffic:
# cutover happens later by swapping tabiri-web-backend's backend from the
# instance group to the serverless NEG below. The Cloud Run service and the
# scheduler job are created only once cloud_run_image is set, because the
# image must exist in Artifact Registry first.

data "google_project" "current" {
  project_id = var.project_id
}

locals {
  # Deterministic service URL; referencing the service's own uri attribute
  # would create a cycle (the sync audience env var points at the service).
  cloud_run_url      = "https://${local.application_name}-${data.google_project.current.number}.${var.region}.run.app"
  hubspot_sync_url   = "${local.cloud_run_url}/internal/hubspot-sync"
  cloud_run_deployed = var.cloud_run_image != ""
}

resource "google_artifact_registry_repository" "web" {
  location      = var.region
  repository_id = local.application_name
  description   = "Website release images"
  format        = "DOCKER"

  depends_on = [google_project_service.required]
}

resource "google_service_account" "run" {
  account_id   = "tabiri-web-run"
  display_name = "Tabiri website Cloud Run runtime"

  depends_on = [google_project_service.required]
}

resource "google_service_account" "scheduler" {
  account_id   = "tabiri-web-scheduler"
  display_name = "Cloud Scheduler invoker for the HubSpot sync endpoint"

  depends_on = [google_project_service.required]
}

resource "google_project_iam_member" "run_logging_writer" {
  project = var.project_id
  role    = "roles/logging.logWriter"
  member  = google_service_account.run.member
}

resource "google_project_iam_member" "run_monitoring_writer" {
  project = var.project_id
  role    = "roles/monitoring.metricWriter"
  member  = google_service_account.run.member
}

resource "google_project_iam_member" "run_cloudsql_client" {
  project = var.project_id
  role    = "roles/cloudsql.client"
  member  = google_service_account.run.member
}

# --- Cloud SQL -------------------------------------------------------------

resource "google_sql_database_instance" "web" {
  name             = "tabiri-web-sql"
  database_version = "POSTGRES_18"
  region           = var.region

  settings {
    edition           = "ENTERPRISE"
    tier              = "db-f1-micro"
    availability_type = "ZONAL"
    disk_type         = "PD_SSD"
    disk_size         = 10

    backup_configuration {
      enabled                        = true
      point_in_time_recovery_enabled = true
    }

    ip_configuration {
      # No authorized networks: connections go through the Cloud SQL
      # connector socket that Cloud Run mounts at /cloudsql, which requires
      # IAM (roles/cloudsql.client) in addition to database credentials.
      ipv4_enabled = true
    }
  }

  deletion_protection = true

  depends_on = [google_project_service.required]
}

resource "google_sql_database" "app" {
  name     = "tabiri"
  instance = google_sql_database_instance.web.name
}

# URL-safe characters only: the password is embedded in DATABASE_URL.
resource "random_password" "database" {
  length  = 32
  special = false
}

resource "google_sql_user" "app" {
  name     = "tabiri-app"
  instance = google_sql_database_instance.web.name
  password = random_password.database.result
}

resource "google_secret_manager_secret" "database_url" {
  secret_id = "tabiri-database-url"

  replication {
    auto {}
  }

  depends_on = [google_project_service.required]
}

resource "google_secret_manager_secret_version" "database_url" {
  secret = google_secret_manager_secret.database_url.id
  secret_data = join("", [
    "postgres://",
    google_sql_user.app.name,
    ":",
    random_password.database.result,
    "@/",
    google_sql_database.app.name,
    "?host=/cloudsql/",
    google_sql_database_instance.web.connection_name,
  ])
}

resource "google_secret_manager_secret_iam_member" "database_url_reader" {
  secret_id = google_secret_manager_secret.database_url.id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.run.member
}

# The Cloud Run runtime reads the same application secrets as the VM runtime.
resource "google_secret_manager_secret_iam_member" "run_turnstile_reader" {
  secret_id = google_secret_manager_secret.turnstile_secret_key.id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.run.member
}

resource "google_secret_manager_secret_iam_member" "run_form_hmac_reader" {
  secret_id = google_secret_manager_secret.form_hmac_key.id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.run.member
}

resource "google_secret_manager_secret_iam_member" "run_hubspot_reader" {
  secret_id = google_secret_manager_secret.hubspot_service_key.id
  role      = "roles/secretmanager.secretAccessor"
  member    = google_service_account.run.member
}

# --- Cloud Run service -----------------------------------------------------

resource "google_cloud_run_v2_service" "web" {
  count = local.cloud_run_deployed ? 1 : 0

  name                = local.application_name
  location            = var.region
  deletion_protection = true

  # Reachable through the load balancer and from internal Google sources;
  # Cloud Scheduler's OIDC-authenticated queue-pump requests count as
  # internal. Direct public access to the run.app URL is blocked.
  ingress = "INGRESS_TRAFFIC_INTERNAL_LOAD_BALANCER"

  template {
    service_account = google_service_account.run.email

    scaling {
      # One warm instance avoids cold starts for site visitors.
      min_instance_count = 1
      max_instance_count = 3
    }

    volumes {
      name = "cloudsql"
      cloud_sql_instance {
        instances = [google_sql_database_instance.web.connection_name]
      }
    }

    containers {
      image = var.cloud_run_image

      resources {
        limits = {
          cpu    = "1"
          memory = "512Mi"
        }
        cpu_idle          = true
        startup_cpu_boost = true
      }

      ports {
        container_port = 8080
      }

      volume_mounts {
        name       = "cloudsql"
        mount_path = "/cloudsql"
      }

      env {
        name  = "APP_ENV"
        value = "production"
      }
      env {
        name  = "TURNSTILE_SITE_KEY"
        value = var.turnstile_site_key
      }
      env {
        name  = "TURNSTILE_ALLOWED_HOSTNAMES"
        value = var.turnstile_allowed_hostnames
      }
      env {
        name  = "HUBSPOT_SYNC_AUDIENCE"
        value = local.hubspot_sync_url
      }
      env {
        name  = "HUBSPOT_SYNC_INVOKER"
        value = google_service_account.scheduler.email
      }
      env {
        name = "DATABASE_URL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.database_url.secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "HUBSPOT_SERVICE_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.hubspot_service_key.secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "TURNSTILE_SECRET_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.turnstile_secret_key.secret_id
            version = "latest"
          }
        }
      }
      env {
        name = "FORM_HMAC_KEY"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.form_hmac_key.secret_id
            version = "latest"
          }
        }
      }

      startup_probe {
        http_get {
          path = "/healthz"
        }
        initial_delay_seconds = 2
        period_seconds        = 5
        failure_threshold     = 6
      }

      liveness_probe {
        http_get {
          path = "/healthz"
        }
        period_seconds = 30
      }
    }
  }

  depends_on = [
    google_secret_manager_secret_version.database_url,
    google_secret_manager_secret_iam_member.database_url_reader,
    google_secret_manager_secret_iam_member.run_turnstile_reader,
    google_secret_manager_secret_iam_member.run_form_hmac_reader,
    google_secret_manager_secret_iam_member.run_hubspot_reader,
    google_project_iam_member.run_cloudsql_client,
  ]
}

# The website is public; the sync endpoint protects itself with OIDC token
# validation inside the application.
resource "google_cloud_run_v2_service_iam_member" "public" {
  count = local.cloud_run_deployed ? 1 : 0

  name     = google_cloud_run_v2_service.web[0].name
  location = var.region
  role     = "roles/run.invoker"
  member   = "allUsers"
}

resource "google_cloud_run_v2_service_iam_member" "scheduler_invoker" {
  count = local.cloud_run_deployed ? 1 : 0

  name     = google_cloud_run_v2_service.web[0].name
  location = var.region
  role     = "roles/run.invoker"
  member   = google_service_account.scheduler.member
}

# --- Serverless NEG (cutover target for tabiri-web-backend) ----------------

resource "google_compute_region_network_endpoint_group" "web" {
  count = local.cloud_run_deployed ? 1 : 0

  name                  = "tabiri-web-serverless-neg"
  region                = var.region
  network_endpoint_type = "SERVERLESS"

  cloud_run {
    service = google_cloud_run_v2_service.web[0].name
  }
}

# --- Cloud Scheduler queue pump --------------------------------------------

resource "google_cloud_scheduler_job" "hubspot_sync" {
  count = local.cloud_run_deployed ? 1 : 0

  name             = "tabiri-web-hubspot-sync"
  description      = "Drains the HubSpot lead-sync queue."
  region           = var.region
  schedule         = "*/15 * * * *"
  time_zone        = "Etc/UTC"
  attempt_deadline = "90s"

  retry_config {
    retry_count = 1
  }

  http_target {
    http_method = "POST"
    uri         = local.hubspot_sync_url

    oidc_token {
      service_account_email = google_service_account.scheduler.email
      audience              = local.hubspot_sync_url
    }
  }

  depends_on = [google_cloud_run_v2_service.web]
}
