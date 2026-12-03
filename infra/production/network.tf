resource "google_compute_network" "web" {
  name                    = "tabiri-web-network"
  auto_create_subnetworks = false
  routing_mode            = "REGIONAL"

  depends_on = [google_project_service.required]
}

resource "google_compute_subnetwork" "web" {
  name                     = "tabiri-web-subnet"
  region                   = var.region
  network                  = google_compute_network.web.id
  ip_cidr_range            = "10.20.0.0/24"
  private_ip_google_access = true
}

resource "google_compute_router" "web" {
  name    = "tabiri-web-router"
  region  = var.region
  network = google_compute_network.web.id
}

# Egress-only internet access for the VM, which has no external IP and
# receives inbound traffic exclusively through the load balancer.
resource "google_compute_router_nat" "web" {
  name   = "tabiri-web-nat"
  router = google_compute_router.web.name
  region = var.region

  nat_ip_allocate_option             = "AUTO_ONLY"
  source_subnetwork_ip_ranges_to_nat = "LIST_OF_SUBNETWORKS"

  subnetwork {
    name                    = google_compute_subnetwork.web.id
    source_ip_ranges_to_nat = ["ALL_IP_RANGES"]
  }

  log_config {
    enable = true
    filter = "ERRORS_ONLY"
  }
}

resource "google_compute_firewall" "load_balancer" {
  name      = "tabiri-web-allow-load-balancer"
  network   = google_compute_network.web.name
  direction = "INGRESS"

  source_ranges = [
    "35.191.0.0/16",
    "130.211.0.0/22",
  ]
  target_tags = [local.network_tag]

  allow {
    protocol = "tcp"
    ports    = ["4000"]
  }
}

resource "google_compute_firewall" "iap_ssh" {
  name      = "tabiri-web-allow-iap-ssh"
  network   = google_compute_network.web.name
  direction = "INGRESS"

  source_ranges = ["35.235.240.0/20"]
  target_tags   = [local.network_tag]

  allow {
    protocol = "tcp"
    ports    = ["22"]
  }
}
