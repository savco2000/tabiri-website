# Deployment and edge configuration

## Local development and CSS

Run the site from the repository root with `go run ./cmd/web/`. It listens on
port 4000 by default. Edit the CSS in `ui/static/css/` directly; the server
serves it without a frontend build or Node.js. Reload the page after changes.
`components.css` contains authored component styles and is loaded after
`styles.css` for its design tokens and cascade layers. `fonts.css` defines the
local fonts.

`styles.css` contains the site's base styles, design tokens, and cascade
layers. Form controls use project-owned component styles in `components.css`.
Templates use component classes; utility classes are no longer generated.
Some migrated CSS originated in Tailwind-generated output, so retain the
Tailwind license in `ui/static/css/TAILWIND-LICENSE.txt`.

Production releases still require a Go binary and the `ui/` and `content/`
directories; no frontend asset build is needed.

## Terraform rollout

Terraform configuration lives under `infra/`. The rollout is intentionally
staged: `infra/production` provisions the application foundation and VM before
routing traffic. Terraform now manages the imported `tabirianalytics-map` URL
map and `tabirianalytics-proxy` HTTPS proxy in addition to the application
backend and dual-host managed certificate.

Zonal resources use `us-east1-b`; regional resources use its parent region,
`us-east1`.

First initialize and apply the state bucket:

```bash
terraform -chdir=infra/bootstrap init
terraform -chdir=infra/bootstrap plan -out=bootstrap.tfplan
terraform -chdir=infra/bootstrap apply bootstrap.tfplan
```

Then initialize and review the production foundation:

```bash
terraform -chdir=infra/production init
terraform -chdir=infra/production plan -out=production.tfplan
```

The default `deploy_application = false` creates the isolated network, runtime
identity, private release bucket, Secret Manager containers, persistent SQLite
disk, snapshot schedule, health check, and empty application backend. It does
not create the VM.

Before enabling the VM:

1. Upload a versioned release archive containing `tabiri-web`, `ui/`, and
   `content/` to the private release bucket.
2. Add versions to `tabiri-turnstile-secret`, `tabiri-form-hmac-key`, and
   `tabiri-hubspot-private-app-token`.
3. Set the production Turnstile site key, release object, and SHA-256 checksum
   in an untracked `terraform.tfvars`.
4. Set `deploy_application = true`.
5. Review and apply a new plan.
6. Confirm that `tabiri-web-backend` is healthy.

### Static asset caching

Cloud CDN is enabled on `tabiri-web-backend` with `CACHE_ALL_STATIC`: edge
POPs cache static MIME types (JS, CSS, images, fonts) for up to an hour, while
HTML pages and any response carrying `Set-Cookie` are never cached. The Go app
marks successful `/static/` responses `public, max-age=3600`; error responses
stay uncached. `serve_while_stale` keeps cached assets available while the VM
is replaced during releases.

Static asset filenames are not fingerprinted, so after deploying a release
that changes anything under `ui/static/`, invalidate the cached copies:

```bash
gcloud compute url-maps invalidate-cdn-cache tabirianalytics-map \
  --project=tabiri-public-sites --path='/static/*'
```

Invalidation completes within a few minutes; browsers may hold their own copy
for up to the one-hour `max-age` after that.

### VM monitoring

The VM startup script installs and enables the Google Cloud Ops Agent. It
publishes guest memory metrics to Cloud Monitoring and host logs to Cloud
Logging. Terraform also manages an HTTPS uptime check for
`https://tabirianalytics.com/healthz`, an alert for failed checks, and an alert
when VM memory usage stays above 85% for 10 minutes.

Alert policies have no notification recipients by default. To receive notices,
set `notification_channel_ids` in the untracked `terraform.tfvars` to existing
Cloud Monitoring notification-channel resource names, such as
`projects/PROJECT_ID/notificationChannels/CHANNEL_ID`.

Changing the startup script requires replacing the VM. Review the plan for
downtime and deletion-protection effects; after replacement, verify the VM is
back in `tabiri-web-instance-group` before checking backend health.

The HubSpot CRM integration stores its service key in
`tabiri-hubspot-private-app-token`. Keep the service key out of source control,
application logs, SQLite, and Terraform variables.

### HubSpot CRM configuration

- Portal ID: `52292760`
- Service key scopes:
  - `crm.objects.contacts.read`
  - `crm.objects.contacts.write`
  - `communication_preferences.read_write`
- Newsletter subscription type: `Tabiri newsletter`
- Newsletter subscription type ID: `4078871385`

The Contact property contract is:

| Internal name | Field type |
|---|---|
| `tabiri_engagement_types` | Multiple checkboxes |
| `tabiri_latest_submission_at` | Date and time picker |
| `tabiri_latest_lead_source` | Dropdown select |
| `tabiri_workflow_bottleneck` | Multi-line text |
| `tabiri_workflow_name` | Single-line text |
| `tabiri_assessment_result` | Single-line text |
| `tabiri_assessment_score` | Number |
| `tabiri_partner_client_volume` | Dropdown select |
| `tabiri_partner_primary_vertical` | Single-line text |
| `tabiri_partner_delivery_constraint` | Multi-line text |

Use the engagement values `commercial_lead`, `partner`, and `newsletter`.
Commercial and partner submissions remain non-marketing contacts. Only an
explicit newsletter submission may update the `Tabiri newsletter`
communication preference.

The application reads `HUBSPOT_SERVICE_KEY` from the protected systemd
environment file. Production startup fails when the key is absent; development
leaves synchronization disabled when it is absent. The worker claims ready
`lead_submissions` rows without holding a database transaction during HubSpot
requests, retries transient failures up to eight times with exponential
backoff, and recovers claims left in `processing` for more than five minutes.
Validation and authorization failures remain in `failed` without an automatic
retry. Monitor `hubspot.sync.count` by `hubspot.sync.outcome` and inspect
`last_sync_error` for failed rows without exposing submitted email addresses in
logs.

Migration 5 installs temporary, one-way SQLite triggers from the three legacy
submission tables to `lead_submissions`. This keeps submissions made by a
rolled-back application version in the unified HubSpot queue. Remove the
triggers and legacy tables only after the unified intake path has completed its
rollback window. The active contact, partner-contact, and newsletter handlers
write directly to `lead_submissions`; they do not dual-write to the legacy
tables.

Production routes `tabirianalytics.com` to `tabiri-web-backend`.
`www.tabirianalytics.com` terminates TLS with the same managed certificate and
permanently redirects to the apex hostname while preserving paths and query
strings. When switching away from a CDN-enabled backend bucket, invalidate the
URL map cache and wait for cached paths to reach the application before
retiring rollback resources.

The apex URL map returns `302 Found` for legacy `.html` page and blog-post URLs
that predate the current extensionless routes, and for the legacy
`/assets/svg/logo.svg` path now served from `/static/svg/logo.svg`. These
exact-path edge redirects preserve query strings, including social campaign
parameters. They can be retired from the `apex-application` path matcher
without deploying the application binary.

## Hosting boundary

The production site uses the `tabiri-public-sites` project, a Compute Engine VM
in `us-east1-b`, the `tabiri-web-backend` backend service, and the
`tabirianalytics-map` HTTPS load balancer URL map. TLS terminates at the load
balancer. The legacy `tabirianalytics-backend` backend bucket and
`www.tabirianalytics.com` Cloud Storage bucket remain available as rollback
resources but are not on the active route.

Cloud Storage serves files, not Go handlers or Go templates. This repository's
contact, partner-contact, and newsletter POST handlers, signed form proofs, and
Turnstile verification need a running Go backend. Uploading templates or rendering
forms once does **not** provide working form submissions. A production Go
deployment also needs persistent SQLite storage; an ephemeral instance filesystem
is not sufficient. Terraform attaches the `tabiri-web-data` persistent disk for
the database and schedules daily snapshots.

## Discovery files and health

The files in `cmd/web/public/` are embedded in the Go binary and served at:

| URL | Content type | Cache-Control |
| --- | --- | --- |
| `/robots.txt` | `text/plain; charset=utf-8` | `public, max-age=3600` |
| `/sitemap.xml` | `application/xml; charset=utf-8` | `public, max-age=3600` |
| `/.well-known/security.txt` | `text/plain; charset=utf-8` | `public, max-age=3600` |
| `/healthz` | `text/plain; charset=utf-8` | `no-store` |

For the Go app, `/healthz` is a lightweight HTTP liveness probe returning `200`
and `ok`. It does not check database readiness or external providers. On the
bucket, it is only a delivery probe for a static object, not backend health.

The sitemap lists published canonical page URLs and all blog posts, excluding
the unapproved legal drafts. Update it when publishing or removing pages/posts;
the Go tests fail if it drifts from the available pages. Before uploading it,
verify every listed URL is also published on the static site at the exact
extensionless path. The sitemap does not create bucket routes.

The monitored security reporting contact is
`mailto:savannah.kadima@tabirianalytics.com`. Renew the `Expires` field in
`cmd/web/public/.well-known/security.txt` **before October 1, 2027**, then redeploy
it. No finalized disclosure policy or safe-harbor commitment is implied.

### Upload to the existing bucket (manual, requires approval)

Run from the repository root after reviewing the destination and existing
objects. These commands overwrite only the four named discovery/probe objects;
they do not deploy the HTML, CSS, or JavaScript changes.

```bash
gcloud storage cp cmd/web/public/robots.txt gs://www.tabirianalytics.com/robots.txt \
  --project=tabiri-public-sites --content-type='text/plain; charset=utf-8' --cache-control='public, max-age=3600'
gcloud storage cp cmd/web/public/sitemap.xml gs://www.tabirianalytics.com/sitemap.xml \
  --project=tabiri-public-sites --content-type='application/xml; charset=utf-8' --cache-control='public, max-age=3600'
gcloud storage cp cmd/web/public/.well-known/security.txt gs://www.tabirianalytics.com/.well-known/security.txt \
  --project=tabiri-public-sites --content-type='text/plain; charset=utf-8' --cache-control='public, max-age=3600'
gcloud storage cp cmd/web/public/healthz gs://www.tabirianalytics.com/healthz \
  --project=tabiri-public-sites --content-type='text/plain; charset=utf-8' --cache-control='no-store'
```

Check the backend's cache mode first. `FORCE_CACHE_ALL` can override `no-store`;
use `CACHE_ALL_STATIC` or `USE_ORIGIN_HEADERS` if the probe must not be cached.
Invalidate existing cached responses (including cached 404s) for these four exact
paths using `gcloud compute url-maps invalidate-cdn-cache tabirianalytics-map
--project=tabiri-public-sites --path=PATH`, once per path.

## Security headers

The Go app sends CSP on all responses and HSTS when `APP_ENV=production`. It
intentionally does not infer production HTTPS from user-supplied forwarding
headers. Production must be HTTPS at the edge; development does not emit HSTS.
HSTS uses `max-age=31536000` without `includeSubDomains` or preload, so it does
not assert that unrelated subdomains support HTTPS.

For bucket hosting, Go middleware never runs. Apply headers on the backend
bucket instead. Inspect and save the existing configuration before changing it:

```bash
gcloud compute backend-buckets describe tabirianalytics-backend \
  --project=tabiri-public-sites --format=yaml
```

The following is the full proposed custom-response-header list. Merge any
existing unrelated headers before applying it; do not discard existing
configuration. **Do not run without approval to change production.**

```bash
gcloud compute backend-buckets update tabirianalytics-backend \
  --project=tabiri-public-sites \
  --custom-response-header="Strict-Transport-Security: max-age=31536000" \
  --custom-response-header="Content-Security-Policy: default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; script-src 'self' https://challenges.cloudflare.com https://www.googletagmanager.com; style-src 'self' 'unsafe-inline'; img-src 'self' data: https://*.google-analytics.com https://*.googletagmanager.com; font-src 'self'; connect-src 'self' https://challenges.cloudflare.com https://*.google-analytics.com https://*.analytics.google.com https://*.googletagmanager.com https://*.google.com; frame-src https://challenges.cloudflare.com https://www.youtube-nocookie.com https://www.googletagmanager.com" \
  --custom-response-header="X-Content-Type-Options: nosniff" \
  --custom-response-header="X-Frame-Options: DENY" \
  --custom-response-header="Referrer-Policy: strict-origin-when-cross-origin" \
  --custom-response-header="Permissions-Policy: camera=(), microphone=(), geolocation=()"
```

CSP allows local assets, Cloudflare Turnstile, consent-gated Google Tag
Manager/Google Analytics, and the YouTube privacy-enhanced embed. Inline styles
remain allowed for the existing SVG diagram and style attributes; inline
scripts, `eval`, plugins, framing this site, and cross-origin form submissions
are blocked. CSP is not an analytics-consent mechanism; keep the consent gate.

Review the **published GTM container** before enforcement: custom HTML tags,
custom JavaScript variables, Google Ads, preview/debug tools, and third-party
tags can require additional sources or refactoring. Do not broadly enable
`unsafe-inline` or `unsafe-eval` for scripts. On staging, try the policy first
as `Content-Security-Policy-Report-Only`, inspect browser CSP violations, then
switch to the enforcing header above after testing forms, analytics after
accept/reject, SVG rendering, and video playback. Report-only alone does not
protect the site. The backend bucket policy must be tested against the actual
static HTML as well, since it can differ from these templates.

If later routing to the Go app, avoid conflicting edge/app CSP headers:
browsers enforce all supplied policies. Forward dynamic forms to the app and
do not cache pages containing per-request form proofs or form POST responses.

## Google tag gateway

Production serves the consent-gated GTM container through the first-party
`/metrics/` path. Terraform routes that path on both production hostnames to an
HTTPS backend service backed by a global internet NEG for
`gtm-wh3cmbpj.fps.goog`. The backend supplies Google's required host and
geolocation headers. Cloud CDN and Cloud Armor are not required for this
backend.

Keep `/metrics/` reserved for Google tag gateway traffic. The analytics loader
must remain behind the existing consent gate; rejecting analytics must not
request the gateway path. After applying the Terraform change and deploying the
matching application release, verify:

```bash
curl --fail --silent https://tabirianalytics.com/metrics/healthy
curl --fail --silent \
  'https://tabirianalytics.com/metrics/?validate_geo=healthy'
```

Both commands must return `ok`. In a browser, reject analytics and confirm that
no `/metrics/` or GA4 collection requests are sent. Then accept analytics and
confirm that the GTM script, `page_view`, and conversion events use the
first-party `/metrics/` path without duplicate events.

## Verify after rollout

```bash
curl --fail --silent --show-error https://tabirianalytics.com/robots.txt
curl --fail --silent --show-error https://tabirianalytics.com/sitemap.xml
curl --fail --silent --show-error https://tabirianalytics.com/.well-known/security.txt
curl --fail --silent --show-error -D - https://tabirianalytics.com/healthz
curl --fail --silent --show-error -I https://tabirianalytics.com/
```

Verify content types, expected bodies (not a fallback HTML page), security
headers, health cache behavior, exact sitemap URLs, and that the footer no
longer claims "All Systems Operational". Test GET and HEAD on the Go app.
For rollback, restore the saved custom header list and previous object versions;
removing HSTS does not erase an already cached browser HSTS policy.

References: [backend-bucket header flags](https://cloud.google.com/sdk/gcloud/reference/compute/backend-buckets/update),
[Google Tag Manager CSP guidance](https://developers.google.com/tag-platform/security/guides/csp).
