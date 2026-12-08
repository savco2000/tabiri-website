CREATE TABLE IF NOT EXISTS lead_submissions (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    submission_type text NOT NULL
        CHECK (submission_type IN ('commercial_lead', 'partner', 'newsletter')),
    email text NOT NULL,
    first_name text NOT NULL DEFAULT '',
    full_name text NOT NULL DEFAULT '',
    agency_name text NOT NULL DEFAULT '',
    workflow_bottleneck text NOT NULL DEFAULT '',
    workflow_name text NOT NULL DEFAULT '',
    assessment_result text NOT NULL DEFAULT '',
    assessment_score text NOT NULL DEFAULT '',
    assessment_answers text NOT NULL DEFAULT '',
    client_volume text NOT NULL DEFAULT ''
        CHECK (client_volume IN ('', '1-10', '11-50', '50+')),
    primary_vertical text NOT NULL DEFAULT '',
    delivery_constraint text NOT NULL DEFAULT '',
    consent_given boolean NOT NULL DEFAULT false,
    consent_recorded_date timestamptz,
    utm_source text NOT NULL DEFAULT '',
    utm_medium text NOT NULL DEFAULT '',
    utm_campaign text NOT NULL DEFAULT '',
    utm_content text NOT NULL DEFAULT '',
    referrer text NOT NULL DEFAULT '',
    spam_status text NOT NULL DEFAULT 'review'
        CHECK (spam_status IN ('accepted', 'review', 'rejected')),
    spam_reasons text NOT NULL DEFAULT '[]',
    lead_status text NOT NULL DEFAULT 'new'
        CHECK (lead_status IN ('new', 'contacted', 'qualified', 'disqualified', 'archived')),
    turnstile_verified_at timestamptz NOT NULL DEFAULT now(),
    sync_status text NOT NULL DEFAULT 'pending'
        CHECK (sync_status IN ('pending', 'processing', 'synced', 'failed')),
    sync_attempts bigint NOT NULL DEFAULT 0 CHECK (sync_attempts >= 0),
    next_attempt_date timestamptz,
    last_attempt_date timestamptz,
    last_sync_error text NOT NULL DEFAULT '',
    hubspot_contact_id text NOT NULL DEFAULT '',
    synced_date timestamptz,
    submitted_date timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_lead_submissions_sync_queue
    ON lead_submissions (sync_status, next_attempt_date, submitted_date);
