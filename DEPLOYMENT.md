# Deployment and edge configuration

## Local development and CSS

The application stores lead submissions in PostgreSQL. The Dev Container
installs PostgreSQL 18 (matching Cloud SQL) and starts it whenever the
container starts. It creates the `tabiri` role (password `tabiri`) and the
`tabiri` and `tabiri_test` databases if they do not already exist. Rebuild the
Dev Container after pulling these changes. Existing roles and databases are not
reset; startup fails if their credentials or ownership conflict with the local
configuration. Database data stored in the container is lost on rebuild unless
backed up separately.

Outside the Dev Container, install PostgreSQL 18 (use the
[pgdg apt repository](https://wiki.postgresql.org/wiki/Apt) where the distro
packages an older major) and configure the same role and databases.

On Debian, start the local PostgreSQL 18 cluster if it is stopped and verify
that it accepts connections:

```bash
sudo pg_ctlcluster 18 main start
pg_isready -h 127.0.0.1 -p 5432
```

On a fresh cluster, create the application role and databases:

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

## Terraform rollout and releases

Terraform configuration lives under `infra/`. `infra/production` provisions
the serverless application platform — Artifact Registry, a Cloud SQL
PostgreSQL 18 instance (Enterprise edition, automated backups with
point-in-time recovery), the `tabiri-web` Cloud Run service, a serverless NEG
behind `tabiri-web-backend`, and a Cloud Scheduler job that triggers the
HubSpot queue pump every 15 minutes — plus the imported `tabirianalytics-map`
URL map, `tabirianalytics-proxy` HTTPS proxy, application backend, and
dual-host managed certificate.

Regional resources use `us-east1`.

First initialize and apply the state bucket:

```bash
terraform -chdir=infra/bootstrap init
terraform -chdir=infra/bootstrap plan -out=bootstrap.tfplan
terraform -chdir=infra/bootstrap apply bootstrap.tfplan
```

Then initialize and review the production platform:

```bash
terraform -chdir=infra/production init
terraform -chdir=infra/production plan -out=production.tfplan
```

With `cloud_run_image` empty, Terraform creates the platform foundation
(registry, database, service accounts, Secret Manager containers, scheduler
identity, empty application backend) without the Cloud Run service. Before
the first service deployment, add versions to `tabiri-turnstile-secret`,
`tabiri-form-hmac-key`, and `tabiri-hubspot-private-app-token`, and set the
production Turnstile site key in an untracked `terraform.tfvars`.

### CI and releases

`.github/workflows/ci.yml` runs the Go tests against PostgreSQL 18, verifies
modules, runs `go vet`, and builds the container on pull requests and pushes to
`main`. A successful push to `main` or a manual run on `main` proceeds to the
`production` environment. Configure its protection rules **before** enabling
the workflow; require reviewers and restrict deployments to `main`. Without
these rules, GitHub does not provide an approval gate. Protect `main` and
require the CI test job to pass before merging.

Before the first automated release:

1. Apply the Terraform foundation and create the initial Cloud Run service
  using the manual process below. Provision the production secrets described
  above. The release guard intentionally rejects service creation and other
  infrastructure changes.
2. Configure Google Workload Identity Federation for GitHub Actions and a
  deployment service account. Map the GitHub OIDC claims and restrict the
  provider to this repository's immutable `repository_id`, the `main` ref,
  and the `production` environment. Grant the GitHub principal permission to
  impersonate the service account; do not create a service-account key.
3. Give the deployment identity Artifact Registry writer access to the web
  repository, read and write access to the production state bucket, Cloud Run
  update access, permission to act as the Cloud Run runtime service account,
  permission to invalidate the URL map CDN cache, and the read permissions
  needed for Terraform to refresh all production resources. Scope roles to the
  individual resources where possible. Validate access with a Terraform plan.
4. In the GitHub `production` environment, set variables
  `GCP_WORKLOAD_IDENTITY_PROVIDER` (the full provider resource name) and
  `GCP_DEPLOY_SERVICE_ACCOUNT` (the service-account email). Set the secret
  `PRODUCTION_TFVARS_JSON` to a JSON object containing all production
  Terraform variables that differ from their defaults, including the actual
  `turnstile_site_key` and any `notification_channel_ids`. Do not include
  `cloud_run_image`; the pipeline supplies it. Do not put application secret
  values in this object.

After approval, the workflow builds and pushes an image tagged with the full
commit SHA, then plans and applies the exact pushed image digest. It rejects
plans that change anything other than the existing Cloud Run service's image,
including unknown changes and output changes. Resolve unrelated drift or
infrastructure changes through a separately reviewed Terraform apply. A queued
run checks that its commit is still the tip of `main` before building and
again before applying; rerun CI on the current tip if it is superseded.
Cloud Run's `/healthz` startup probe gates the revision, after which the
workflow invalidates `/static/*` and checks the public `/health` endpoint.
Schema migrations run at startup; a failed health check does not automatically
roll back a deployment or a migration.

The Go toolchain, container base images, PostgreSQL service, Terraform, Cloud
SDK, provider lock file, and GitHub actions are pinned. Refresh these pins
deliberately for security updates. Hosted runner and Docker implementation
updates mean this is not a promise of byte-for-byte reproducible image builds;
the digest ensures Terraform deploys the exact image built for that run.

### Manual deployment and rollback

For initial setup, build and push an image from the repository root:

```bash
image="us-east1-docker.pkg.dev/tabiri-public-sites/tabiri-web/tabiri-web"
tag="$(git rev-parse HEAD)"
gcloud auth configure-docker us-east1-docker.pkg.dev
docker build --platform linux/amd64 -t "$image:$tag" .
docker push "$image:$tag"
docker image inspect "$image:$tag" --format '{{index .RepoDigests 0}}'
```

Use the printed immutable digest for `cloud_run_image` in the local production
`terraform.tfvars`.
Run `terraform -chdir=infra/production plan -out=production.tfplan`, review
the complete plan, and apply it with
`terraform -chdir=infra/production apply production.tfplan`. For a rollback,
use the previous image digest. Invalidate the CDN afterward. Direct Cloud Run
traffic changes can provide an emergency rollback but must be reconciled with
Terraform before the next release. Database migrations may not be reversible;
check migration compatibility before rolling back.

The Cloud Run service accepts traffic only from the load balancer and
internal Google sources; the `run.app` URL is not publicly reachable.
Cloud Scheduler authenticates to `/internal/hubspot-sync` with an OIDC token
for the `tabiri-web-scheduler` service account.

### Static asset caching

Cloud CDN is enabled on `tabiri-web-backend` with `CACHE_ALL_STATIC`: edge
POPs cache static MIME types (JS, CSS, images, fonts) for up to an hour, while
HTML pages and any response carrying `Set-Cookie` are never cached. The Go app
marks successful `/static/` responses `public, max-age=3600`; error responses
stay uncached. `serve_while_stale` keeps cached assets available while a
release deploys.

Static asset filenames are not fingerprinted, so after deploying a release
that changes anything under `ui/static/`, invalidate the cached copies:

```bash
gcloud compute url-maps invalidate-cdn-cache tabirianalytics-map \
  --project=tabiri-public-sites --path='/static/*'
```

Invalidation completes within a few minutes; browsers may hold their own copy
for up to the one-hour `max-age` after that.

### Monitoring

Cloud Run publishes request and container metrics, and the application writes
structured logs to Cloud Logging. Terraform manages an HTTPS uptime check for
`https://tabirianalytics.com/health`, an alert for failed checks, an alert for
elevated Cloud Run 5xx responses, and an alert when Cloud SQL disk utilization
stays above 80%.

Alert policies have no notification recipients by default. To receive notices,
set `notification_channel_ids` in the untracked `terraform.tfvars` to existing
Cloud Monitoring notification-channel resource names, such as
`projects/PROJECT_ID/notificationChannels/CHANNEL_ID`.

The HubSpot CRM integration stores its service key in
`tabiri-hubspot-private-app-token`. Keep the service key out of source control,
application logs, the database, and Terraform variables.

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

The production site uses the `tabiri-public-sites` project, the `tabiri-web`
Cloud Run service in `us-east1` fronted by a serverless NEG on the
`tabiri-web-backend` backend service, and the `tabirianalytics-map` HTTPS load
balancer URL map. TLS terminates at the load balancer. The legacy
`tabirianalytics-backend` backend bucket and `www.tabirianalytics.com` Cloud
Storage bucket were retired in December 2026 after a month without traffic; a
final copy of the static site is archived at
`gs://tabiri-public-sites-releases/archives/www.tabirianalytics.com-static-site-2026-12-03.tar.gz`.
The Compute Engine VM platform (SQLite on a persistent disk behind the same
load balancer) was decommissioned in December 2026 after the Cloud Run
migration.

Cloud Storage serves files, not Go handlers or Go templates. This repository's
contact, partner-contact, and newsletter POST handlers, signed form proofs, and
Turnstile verification need a running Go backend. Uploading templates or rendering
forms once does **not** provide working form submissions. A production Go
deployment also needs durable storage for lead submissions, provided by the
`tabiri-web-sql` Cloud SQL instance with automated backups and point-in-time
recovery.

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
curl --fail --silent --show-error -D - https://tabirianalytics.com/health
curl --fail --silent --show-error -I https://tabirianalytics.com/
```

Verify content types, expected bodies (not a fallback HTML page), security
headers, health cache behavior, exact sitemap URLs, and that the footer no
longer claims "All Systems Operational". Test GET and HEAD on the Go app.
Note that removing HSTS does not erase an already cached browser HSTS policy.

References: [Google Tag Manager CSP guidance](https://developers.google.com/tag-platform/security/guides/csp).
