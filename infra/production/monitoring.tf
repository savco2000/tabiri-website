resource "google_monitoring_uptime_check_config" "site_health" {
  project      = var.project_id
  display_name = "Tabiri production HTTPS health"
  timeout      = "10s"
  period       = "60s"

  monitored_resource {
    type = "uptime_url"
    labels = {
      project_id = var.project_id
      host       = "tabirianalytics.com"
    }
  }

  http_check {
    # /health rather than /healthz: the Google Frontend intercepts /healthz
    # on Cloud Run ingress before it reaches the container.
    path         = "/health"
    use_ssl      = true
    validate_ssl = true
  }

  content_matchers {
    content = "ok"
    matcher = "CONTAINS_STRING"
  }

  depends_on = [google_project_service.required]
}

resource "google_monitoring_alert_policy" "uptime_check_failed" {
  project               = var.project_id
  display_name          = "Tabiri production uptime check failed"
  combiner              = "OR"
  severity              = "CRITICAL"
  notification_channels = var.notification_channel_ids

  conditions {
    display_name = "HTTPS health check is failing"

    condition_threshold {
      filter = <<-EOT
        metric.type = "monitoring.googleapis.com/uptime_check/check_passed"
        AND resource.type = "uptime_url"
        AND metric.label.check_id = "${google_monitoring_uptime_check_config.site_health.uptime_check_id}"
      EOT

      comparison      = "COMPARISON_GT"
      threshold_value = 1
      duration        = "120s"

      aggregations {
        alignment_period     = "120s"
        per_series_aligner   = "ALIGN_NEXT_OLDER"
        cross_series_reducer = "REDUCE_COUNT_FALSE"
        group_by_fields      = ["resource.label.*"]
      }

      trigger {
        count = 1
      }
    }
  }

  depends_on = [google_project_service.required]
}

resource "google_monitoring_alert_policy" "cloud_run_server_errors" {
  project               = var.project_id
  display_name          = "Tabiri web Cloud Run 5xx responses"
  combiner              = "OR"
  severity              = "WARNING"
  notification_channels = var.notification_channel_ids

  conditions {
    display_name = "Server error rate is elevated"

    condition_threshold {
      filter = <<-EOT
        metric.type = "run.googleapis.com/request_count"
        AND resource.type = "cloud_run_revision"
        AND resource.labels.service_name = "${local.application_name}"
        AND metric.labels.response_code_class = "5xx"
      EOT

      comparison      = "COMPARISON_GT"
      threshold_value = 0.02
      duration        = "300s"

      aggregations {
        alignment_period     = "300s"
        per_series_aligner   = "ALIGN_RATE"
        cross_series_reducer = "REDUCE_SUM"
      }

      trigger {
        count = 1
      }
    }
  }

  depends_on = [google_project_service.required]
}

resource "google_monitoring_alert_policy" "cloud_sql_disk" {
  project               = var.project_id
  display_name          = "Tabiri web Cloud SQL disk above 80%"
  combiner              = "OR"
  severity              = "WARNING"
  notification_channels = var.notification_channel_ids

  conditions {
    display_name = "Database disk utilization remains high"

    condition_threshold {
      filter = <<-EOT
        metric.type = "cloudsql.googleapis.com/database/disk/utilization"
        AND resource.type = "cloudsql_database"
        AND resource.labels.database_id = "${var.project_id}:${google_sql_database_instance.web.name}"
      EOT

      comparison      = "COMPARISON_GT"
      threshold_value = 0.8
      duration        = "600s"

      aggregations {
        alignment_period   = "300s"
        per_series_aligner = "ALIGN_MEAN"
      }

      trigger {
        count = 1
      }
    }
  }

  depends_on = [google_project_service.required]
}
