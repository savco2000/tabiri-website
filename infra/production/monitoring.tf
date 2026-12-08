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
    # Phase 4 cutover: change to /health. The Google Frontend intercepts
    # /healthz on Cloud Run ingress, so it never reaches the container there.
    path         = "/healthz"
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

resource "google_monitoring_alert_policy" "high_memory" {
  count = var.deploy_application ? 1 : 0

  project               = var.project_id
  display_name          = "Tabiri web VM memory above 85%"
  combiner              = "OR"
  severity              = "WARNING"
  notification_channels = var.notification_channel_ids

  conditions {
    display_name = "Memory usage remains high"

    condition_threshold {
      filter = <<-EOT
        metric.type = "agent.googleapis.com/memory/percent_used"
        AND resource.type = "gce_instance"
        AND resource.labels.project_id = "${var.project_id}"
        AND resource.labels.instance_id = "${google_compute_instance.web[0].instance_id}"
        AND resource.labels.zone = "${var.zone}"
        AND metric.labels.state = "used"
      EOT

      comparison      = "COMPARISON_GT"
      threshold_value = 85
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
