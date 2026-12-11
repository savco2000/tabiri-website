variable "project_id" {
  description = "Google Cloud project that hosts the website."
  type        = string
  default     = "tabiri-public-sites"
}

variable "region" {
  description = "Region for regional application resources."
  type        = string
  default     = "us-east1"
}

variable "zone" {
  description = "Zone for zonal application resources."
  type        = string
  default     = "us-east1-b"
}

variable "release_bucket_name" {
  description = "Globally unique bucket retaining historical release and site archives."
  type        = string
  default     = "tabiri-public-sites-releases"
}

variable "turnstile_site_key" {
  description = "Public Cloudflare Turnstile site key."
  type        = string
  default     = ""
}

variable "turnstile_allowed_hostnames" {
  description = "Comma-separated hostnames accepted in Turnstile responses."
  type        = string
  default     = "www.tabirianalytics.com,tabirianalytics.com"
}

variable "cloud_run_image" {
  description = "Artifact Registry image for the Cloud Run service; empty skips the service, NEG, and scheduler until an image exists."
  type        = string
  default     = ""
}

variable "notification_channel_ids" {
  description = "Existing Cloud Monitoring notification channel resource names; empty disables external notifications."
  type        = list(string)
  default     = []
}
