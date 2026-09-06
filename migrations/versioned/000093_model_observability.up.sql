-- Immutable, tenant-scoped model call accounting. The table intentionally
-- stores no prompt, response, document, image, audio, credential, or raw error
-- payload. price_snapshot is copied at call time so historical reports never
-- depend on mutable current prices.
CREATE TABLE IF NOT EXISTS model_call_ledgers (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    model_owner_tenant_id BIGINT,
    request_id VARCHAR(128) NOT NULL DEFAULT '',
    run_id VARCHAR(64) NOT NULL DEFAULT '',
    case_id VARCHAR(64) NOT NULL DEFAULT '',
    session_id VARCHAR(64) NOT NULL DEFAULT '',
    trace_id VARCHAR(64) NOT NULL DEFAULT '',
    purpose VARCHAR(64) NOT NULL DEFAULT 'unspecified',
    call_type VARCHAR(16) NOT NULL,
    provider VARCHAR(64) NOT NULL DEFAULT '',
    model_id VARCHAR(64) NOT NULL DEFAULT '',
    model_name VARCHAR(255) NOT NULL DEFAULT '',
    config_fingerprint CHAR(64) NOT NULL DEFAULT '',
    prefix_fingerprint CHAR(64) NOT NULL DEFAULT '',
    input_items BIGINT NOT NULL DEFAULT 0 CHECK (input_items >= 0),
    input_bytes BIGINT NOT NULL DEFAULT 0 CHECK (input_bytes >= 0),
    image_count BIGINT NOT NULL DEFAULT 0 CHECK (image_count >= 0),
    audio_millis BIGINT NOT NULL DEFAULT 0 CHECK (audio_millis >= 0),
    prompt_tokens BIGINT NOT NULL DEFAULT 0 CHECK (prompt_tokens >= 0),
    completion_tokens BIGINT NOT NULL DEFAULT 0 CHECK (completion_tokens >= 0),
    total_tokens BIGINT NOT NULL DEFAULT 0 CHECK (total_tokens >= 0),
    cache_read_tokens BIGINT NOT NULL DEFAULT 0 CHECK (cache_read_tokens >= 0),
    cache_write_tokens BIGINT NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    cache_miss_tokens BIGINT NOT NULL DEFAULT 0 CHECK (cache_miss_tokens >= 0),
    embedding_tokens BIGINT NOT NULL DEFAULT 0 CHECK (embedding_tokens >= 0),
    usage_source VARCHAR(16) NOT NULL DEFAULT 'unknown',
    provider_cache_status VARCHAR(16) NOT NULL DEFAULT 'unreported',
    app_cache_hits BIGINT NOT NULL DEFAULT 0 CHECK (app_cache_hits >= 0),
    app_cache_misses BIGINT NOT NULL DEFAULT 0 CHECK (app_cache_misses >= 0),
    app_cache_bytes_read BIGINT NOT NULL DEFAULT 0 CHECK (app_cache_bytes_read >= 0),
    app_cache_bytes_written BIGINT NOT NULL DEFAULT 0 CHECK (app_cache_bytes_written >= 0),
    duration_ms BIGINT NOT NULL DEFAULT 0 CHECK (duration_ms >= 0),
    first_token_ms BIGINT,
    outcome VARCHAR(16) NOT NULL,
    status_code INTEGER,
    error_type VARCHAR(64) NOT NULL DEFAULT '',
    price_version VARCHAR(64) NOT NULL DEFAULT '',
    price_snapshot JSONB,
    estimated_cost_nanos BIGINT NOT NULL DEFAULT 0 CHECK (estimated_cost_nanos >= 0),
    currency VARCHAR(8) NOT NULL DEFAULT '',
    cost_status VARCHAR(24) NOT NULL DEFAULT 'unpriced',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT model_call_ledgers_call_type_check
        CHECK (call_type IN ('chat', 'embedding', 'rerank', 'vlm', 'asr')),
    CONSTRAINT model_call_ledgers_usage_source_check
        CHECK (usage_source IN ('reported', 'estimated', 'unknown')),
    CONSTRAINT model_call_ledgers_cache_status_check
        CHECK (provider_cache_status IN ('unsupported', 'unreported', 'miss', 'hit')),
    CONSTRAINT model_call_ledgers_outcome_check
        CHECK (outcome IN ('success', 'error', 'canceled')),
    CONSTRAINT model_call_ledgers_cost_status_check
        CHECK (cost_status IN ('priced_reported', 'priced_estimated', 'partial', 'unpriced'))
);

CREATE INDEX IF NOT EXISTS idx_model_call_ledgers_tenant_created
    ON model_call_ledgers (tenant_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_model_call_ledgers_tenant_model_created
    ON model_call_ledgers (tenant_id, model_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_model_call_ledgers_tenant_purpose_created
    ON model_call_ledgers (tenant_id, purpose, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_model_call_ledgers_run
    ON model_call_ledgers (tenant_id, run_id) WHERE run_id <> '';
CREATE INDEX IF NOT EXISTS idx_model_call_ledgers_case
    ON model_call_ledgers (tenant_id, run_id, case_id) WHERE case_id <> '';
CREATE INDEX IF NOT EXISTS idx_model_call_ledgers_request
    ON model_call_ledgers (tenant_id, request_id) WHERE request_id <> '';

-- Price versions are append-only. A logical version can be updated only by
-- inserting a new version; deleting a model must not delete its billing history.
CREATE TABLE IF NOT EXISTS model_price_versions (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL CHECK (tenant_id > 0),
    model_id VARCHAR(64) NOT NULL,
    version VARCHAR(64) NOT NULL,
    currency VARCHAR(8) NOT NULL,
    rates JSONB NOT NULL,
    effective_from TIMESTAMPTZ NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (tenant_id, model_id, version)
);

CREATE INDEX IF NOT EXISTS idx_model_price_versions_effective
    ON model_price_versions (tenant_id, model_id, effective_from DESC);
