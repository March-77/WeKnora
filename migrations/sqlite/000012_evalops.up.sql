-- SQLite mirror of versioned migration 000085_evalops. JSON snapshots are
-- stored as TEXT and validated by the Go types at the repository boundary.

CREATE TABLE IF NOT EXISTS evaluation_runs (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    name VARCHAR(255) NOT NULL DEFAULT '',
    config_version INTEGER NOT NULL DEFAULT 1,
    status VARCHAR(24) NOT NULL DEFAULT 'queued',
    gate_status VARCHAR(24) NOT NULL DEFAULT 'not_evaluated',
    dataset_hash VARCHAR(64) NOT NULL DEFAULT '',
    fixture_hash VARCHAR(64) NOT NULL DEFAULT '',
    config_fingerprint VARCHAR(64) NOT NULL DEFAULT '',
    config_snapshot TEXT NOT NULL DEFAULT '{}',
    input_bundle TEXT NOT NULL DEFAULT '{}',
    environment_snapshot TEXT NOT NULL DEFAULT '{}',
    model_snapshot TEXT NOT NULL DEFAULT '{}',
    price_snapshot TEXT NOT NULL DEFAULT '{}',
    summary_snapshot TEXT NOT NULL DEFAULT '{}',
    prompt_version VARCHAR(128) NOT NULL DEFAULT '',
    parser_version VARCHAR(128) NOT NULL DEFAULT '',
    code_commit VARCHAR(128) NOT NULL DEFAULT '',
    image_digest VARCHAR(255) NOT NULL DEFAULT '',
    random_seed INTEGER NOT NULL DEFAULT 0,
    baseline_run_id VARCHAR(36) NOT NULL DEFAULT '',
    temporary_knowledge_base_id VARCHAR(36) NOT NULL DEFAULT '',
    temporary_resource_lease_expires_at DATETIME,
    temporary_resource_released_at DATETIME,
    lease_owner VARCHAR(128) NOT NULL DEFAULT '',
    lease_expires_at DATETIME,
    heartbeat_at DATETIME,
    attempt INTEGER NOT NULL DEFAULT 0,
    total_cases INTEGER NOT NULL DEFAULT 0,
    completed_cases INTEGER NOT NULL DEFAULT 0,
    failed_cases INTEGER NOT NULL DEFAULT 0,
    skipped_cases INTEGER NOT NULL DEFAULT 0,
    error_code VARCHAR(128) NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    requested_by VARCHAR(128) NOT NULL DEFAULT '',
    queued_at DATETIME,
    started_at DATETIME,
    completed_at DATETIME,
    cancel_requested_at DATETIME,
    cancelled_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IN ('queued', 'preparing', 'running', 'cancelling', 'cancelled', 'succeeded', 'failed')),
    CHECK (gate_status IN ('not_evaluated', 'pass', 'fail', 'inconclusive'))
);

CREATE INDEX IF NOT EXISTS idx_evaluation_runs_tenant_status_created
    ON evaluation_runs (tenant_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_evaluation_runs_config_fingerprint
    ON evaluation_runs (tenant_id, config_fingerprint);
CREATE INDEX IF NOT EXISTS idx_evaluation_runs_baseline
    ON evaluation_runs (tenant_id, baseline_run_id);
CREATE INDEX IF NOT EXISTS idx_evaluation_runs_lease
    ON evaluation_runs (tenant_id, lease_expires_at);
CREATE INDEX IF NOT EXISTS idx_evaluation_runs_temp_lease
    ON evaluation_runs (tenant_id, temporary_resource_lease_expires_at)
    WHERE temporary_knowledge_base_id <> '' AND temporary_resource_released_at IS NULL;

CREATE TABLE IF NOT EXISTS evaluation_cases (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    run_id VARCHAR(36) NOT NULL REFERENCES evaluation_runs(id) ON DELETE CASCADE,
    case_key VARCHAR(255) NOT NULL,
    ordinal INTEGER NOT NULL,
    question TEXT NOT NULL,
    expected_answer TEXT NOT NULL DEFAULT '',
    expected_passages TEXT NOT NULL DEFAULT '[]',
    input_snapshot TEXT NOT NULL DEFAULT '{}',
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    classification VARCHAR(64) NOT NULL DEFAULT '',
    generated_answer TEXT NOT NULL DEFAULT '',
    last_successful_stage VARCHAR(64) NOT NULL DEFAULT '',
    attempt INTEGER NOT NULL DEFAULT 0,
    lease_owner VARCHAR(128) NOT NULL DEFAULT '',
    lease_expires_at DATETIME,
    error_code VARCHAR(128) NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    started_at DATETIME,
    completed_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'skipped', 'cancelled')),
    UNIQUE (tenant_id, run_id, case_key),
    UNIQUE (tenant_id, run_id, ordinal)
);

CREATE INDEX IF NOT EXISTS idx_evaluation_cases_run_status
    ON evaluation_cases (tenant_id, run_id, status, ordinal);
CREATE INDEX IF NOT EXISTS idx_evaluation_cases_lease
    ON evaluation_cases (tenant_id, run_id, lease_expires_at);

CREATE TABLE IF NOT EXISTS evaluation_stages (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    run_id VARCHAR(36) NOT NULL REFERENCES evaluation_runs(id) ON DELETE CASCADE,
    case_id VARCHAR(36) NOT NULL REFERENCES evaluation_cases(id) ON DELETE CASCADE,
    stage_name VARCHAR(64) NOT NULL,
    attempt INTEGER NOT NULL DEFAULT 1,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    input_summary TEXT NOT NULL DEFAULT '{}',
    output_snapshot TEXT NOT NULL DEFAULT '{}',
    usage_snapshot TEXT NOT NULL DEFAULT '{}',
    duration_ms INTEGER NOT NULL DEFAULT 0,
    error_code VARCHAR(128) NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    started_at DATETIME,
    completed_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CHECK (status IN ('pending', 'running', 'succeeded', 'failed', 'skipped', 'cancelled')),
    UNIQUE (tenant_id, case_id, stage_name, attempt)
);

CREATE INDEX IF NOT EXISTS idx_evaluation_stages_run_case
    ON evaluation_stages (tenant_id, run_id, case_id, stage_name, attempt);

CREATE TABLE IF NOT EXISTS evaluation_metric_values (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    run_id VARCHAR(36) NOT NULL REFERENCES evaluation_runs(id) ON DELETE CASCADE,
    case_id VARCHAR(36) NOT NULL DEFAULT '',
    category VARCHAR(32) NOT NULL,
    metric_name VARCHAR(128) NOT NULL,
    metric_version VARCHAR(64) NOT NULL,
    value REAL,
    unit VARCHAR(32) NOT NULL DEFAULT '',
    sample_count INTEGER NOT NULL DEFAULT 0,
    ci_low REAL,
    ci_high REAL,
    comparator VARCHAR(32) NOT NULL DEFAULT '',
    metadata TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (tenant_id, run_id, case_id, metric_name, metric_version)
);

CREATE INDEX IF NOT EXISTS idx_evaluation_metrics_run_category
    ON evaluation_metric_values (tenant_id, run_id, category, metric_name);
