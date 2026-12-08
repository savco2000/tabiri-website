# Deployment and edge configuration

## Local development and CSS

The application stores lead submissions in PostgreSQL. For local development
and tests, run a PostgreSQL 18 server (matching Cloud SQL; use the
[pgdg apt repository](https://wiki.postgresql.org/wiki/Apt) where the distro
packages an older major) with a `tabiri` role (password `tabiri`)
owning the `tabiri` (development) and `tabiri_test` (tests) databases:

```bash
sudo -u postgres psql \
  -c "CREATE ROLE tabiri LOGIN PASSWORD 'tabiri' CREATEDB;" \
  -c "CREATE DATABASE tabiri OWNER tabiri;" \
  -c "CREATE DATABASE tabiri_test OWNER tabiri;"
```

Run the site from the repository root with `go run ./cmd/web/`. It listens on
port 4000 by default and connects to the local `tabiri` database; override the
connection string with `DATABASE_URL` or `-db-url`. Schema migrations apply
automatically at startup. Tests use `TEST_DATABASE_URL` (defaulting to the
local `tabiri_test` database) and isolate each test in its own schema.

> **Branch note:** since the PostgreSQL port, releases from this code require
> the Cloud Run + Cloud SQL platform (migration Phases 3–4). It cannot be
> released to the current SQLite-backed VM.

Edit the CSS in `ui/static/css/` directly; the server
serves it without a frontend build or Node.js. Reload the page after changes.
`components.css` contains authored component styles and is loaded after
`styles.css` for its design tokens and cascade layers. `fonts.css` defines the
local fonts.

`styles.css` contains the site's base styles, design tokens, and cascade
layers. Form controls use project-owned component styles in `components.css`.
Templates use component classes; utility classes are no longer generated.
Some migrated CSS originated in Tailwind-generated output, so retain the
Tailwind license in `ui/static/css/TAILWIND-LICENSE.txt`.

Production releases are container images built from the repository `Dockerfile`
(a distroless image bundling the Go binary with the `ui/` and `content/`
directories); no frontend asset build is needed.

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
downtime and deletion-protection effects. Group membership is managed by a
`google_compute_instance_group_membership` resource that is recreated with
the VM, so the same apply re-adds the new instance to
`tabiri-web-instance-group`; still confirm membership before checking
backend health.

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

The application reads `HUBSPOT_SERVICE_KEY` from the environment. Production
startup fails when the key is absent; development leaves synchronization
disabled when it is absent. Synchronization is triggered by Cloud Scheduler
posting to `/internal/hubspot-sync` (every 15 minutes; submission volume is
low). The endpoint verifies a Google OIDC identity token against
`HUBSPOT_SYNC_AUDIENCE` and, when set, requires the token identity to match
`HUBSPOT_SYNC_INVOKER` (the scheduler service account). It fails closed when
the audience is unconfigured, except in development, where an unauthenticated
local `POST` is allowed for testing. Each invocation drains the queue within
the `-hubspot-sync-budget` time budget (default 50s); overlapping invocations
are safe because claims use `FOR UPDATE SKIP LOCKED`. The worker claims ready
`lead_submissions` rows without holding a database transaction during HubSpot
requests, retries transient failures up to eight times with exponential
backoff, and recovers claims left in `processing` for more than five minutes.
Validation and authorization failures remain in `failed` without an automatic
retry. Monitor `hubspot.sync.count` by `hubspot.sync.outcome` and inspect
`last_sync_error` for failed rows without exposing submitted email addresses in
logs.

The SQLite-era legacy submission tables and their one-way mirror triggers were
retired with the PostgreSQL port. The contact, partner-contact, and newsletter
handlers write directly to `lead_submissions`.

Production routes `tabirianalytics.com` to `tabiri-web-backend`.
`www.tabirianalytics.com` terminates TLS with the same managed certificate and
permanently redirects to the apex hostname while preserving paths and query
strings.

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
`www.tabirianalytics.com` Cloud Storage bucket were retired in December 2026
after a month without traffic; a final copy of the static site is archived at
`gs://tabiri-public-sites-releases/archives/www.tabirianalytics.com-static-site-2026-12-03.tar.gz`.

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
| `/health` | `text/plain; charset=utf-8` | `no-store` |

For the Go app, `/healthz` is a lightweight HTTP liveness probe returning `200`
and `ok`. It does not check database readiness or external providers.
`/health` serves the same probe for external monitors: the Google Frontend
intercepts `/healthz` on Cloud Run ingress before it reaches the container, so
only container startup/liveness probes keep using `/healthz`.

The sitemap lists published canonical page URLs and all blog posts, excluding
the unapproved legal drafts. Update it when publishing or removing pages/posts;
the Go tests fail if it drifts from the available pages.

The monitored security reporting contact is
`mailto:savannah.kadima@tabirianalytics.com`. Renew the `Expires` field in
`cmd/web/public/.well-known/security.txt` **before October 1, 2027**, then redeploy
it. No finalized disclosure policy or safe-harbor commitment is implied.

## Security headers

The Go app sends CSP on all responses and HSTS when `APP_ENV=production`. It
intentionally does not infer production HTTPS from user-supplied forwarding
headers. Production must be HTTPS at the edge; development does not emit HSTS.
HSTS uses `max-age=31536000` without `includeSubDomains` or preload, so it does
not assert that unrelated subdomains support HTTPS.

CSP allows local assets, Cloudflare Turnstile, consent-gated Google Tag
Manager/Google Analytics, and the YouTube privacy-enhanced embed. Inline styles
remain allowed for the existing SVG diagram and style attributes; inline
scripts, `eval`, plugins, framing this site, and cross-origin form submissions
are blocked. CSP is not an analytics-consent mechanism; keep the consent gate.
When changing the policy, review the **published GTM container** first: custom
HTML tags, custom JavaScript variables, Google Ads, preview/debug tools, and
third-party tags can require additional sources or refactoring. Do not broadly
enable `unsafe-inline` or `unsafe-eval` for scripts.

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
Note that removing HSTS does not erase an already cached browser HSTS policy.

References: [Google Tag Manager CSP guidance](https://developers.google.com/tag-platform/security/guides/csp).
