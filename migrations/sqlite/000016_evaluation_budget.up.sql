-- Durable evaluation budget reservations and observed upstream request counts.
CREATE TABLE evaluation_budget_usage (
    run_id VARCHAR(64) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    reserved_calls BIGINT NOT NULL DEFAULT 0,
    reserved_cost_nanos BIGINT NOT NULL DEFAULT 0,
    CHECK (tenant_id > 0),
    CHECK (reserved_calls >= 0),
    CHECK (reserved_cost_nanos >= 0)
);
CREATE INDEX idx_evaluation_budget_usage_tenant ON evaluation_budget_usage(tenant_id);
ALTER TABLE model_call_ledgers ADD COLUMN provider_requests BIGINT NOT NULL DEFAULT 0;
