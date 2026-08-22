-- KnoraPlug durable registry.
-- Catalog rows and events are append-only. A catalog revision is never
-- overwritten because an active instance may need its old digest for rollback.

CREATE TABLE IF NOT EXISTS plugin_catalog (
    id BIGSERIAL PRIMARY KEY,
    plugin_id VARCHAR(255) NOT NULL,
    revision BIGINT NOT NULL CHECK (revision > 0),
    api_version VARCHAR(64) NOT NULL,
    kind VARCHAR(64) NOT NULL,
    connector_type VARCHAR(64) NOT NULL DEFAULT '',
    name VARCHAR(255) NOT NULL,
    version VARCHAR(64) NOT NULL,
    image VARCHAR(1024) NOT NULL,
    image_digest VARCHAR(255) NOT NULL,
    manifest_digest VARCHAR(255) NOT NULL DEFAULT '',
    entrypoint VARCHAR(1024) NOT NULL DEFAULT '',
    manifest JSONB NOT NULL DEFAULT '{}'::JSONB,
    config_schema JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_plugin_catalog_revision UNIQUE (plugin_id, revision)
);

CREATE INDEX IF NOT EXISTS idx_plugin_catalog_plugin_created
    ON plugin_catalog (plugin_id, created_at DESC);

CREATE TABLE IF NOT EXISTS plugin_instances (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    plugin_id VARCHAR(255) NOT NULL,
    name VARCHAR(255) NOT NULL,
    catalog_revision BIGINT NOT NULL CHECK (catalog_revision > 0),
    active_digest VARCHAR(255) NOT NULL,
    previous_catalog_revision BIGINT,
    previous_digest VARCHAR(255) NOT NULL DEFAULT '',
    state VARCHAR(32) NOT NULL DEFAULT 'installed',
    -- Non-sensitive settings only. Runtime credential injection is deliberately
    -- outside this table so database/API reads cannot disclose plugin secrets.
    config JSONB NOT NULL DEFAULT '{}'::JSONB,
    status_message TEXT NOT NULL DEFAULT '',
    runtime_ref VARCHAR(512) NOT NULL DEFAULT '',
    node_id VARCHAR(255) NOT NULL DEFAULT '',
    -- Desired generation advances when catalog/config changes. The runtime
    -- copies it to observed_generation only after the new process converges.
    generation BIGINT NOT NULL DEFAULT 1 CHECK (generation > 0),
    observed_generation BIGINT NOT NULL DEFAULT 0 CHECK (observed_generation >= 0),
    last_health_at TIMESTAMP WITH TIME ZONE,
    started_at TIMESTAMP WITH TIME ZONE,
    stopped_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    CONSTRAINT uq_plugin_instances_tenant_plugin UNIQUE (tenant_id, plugin_id),
    CONSTRAINT uq_plugin_instances_tenant_name UNIQUE (tenant_id, name),
    CONSTRAINT fk_plugin_instances_catalog
        FOREIGN KEY (plugin_id, catalog_revision)
        REFERENCES plugin_catalog (plugin_id, revision)
        ON UPDATE RESTRICT ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_plugin_instances_tenant_state
    ON plugin_instances (tenant_id, state);

CREATE TABLE IF NOT EXISTS plugin_events (
    id BIGSERIAL PRIMARY KEY,
    tenant_id BIGINT NOT NULL,
    instance_id VARCHAR(36) NOT NULL DEFAULT '',
    plugin_id VARCHAR(255) NOT NULL DEFAULT '',
    catalog_revision BIGINT NOT NULL DEFAULT 0,
    image_digest VARCHAR(255) NOT NULL DEFAULT '',
    type VARCHAR(64) NOT NULL,
    outcome VARCHAR(16) NOT NULL DEFAULT 'success',
    actor_user_id VARCHAR(36) NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    details JSONB NOT NULL DEFAULT '{}'::JSONB,
    created_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Forward polling is WHERE tenant_id = ? AND id > ? ORDER BY id ASC.
CREATE INDEX IF NOT EXISTS idx_plugin_events_tenant_cursor
    ON plugin_events (tenant_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_events_instance_cursor
    ON plugin_events (tenant_id, instance_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_events_plugin
    ON plugin_events (plugin_id);
CREATE INDEX IF NOT EXISTS idx_plugin_events_type
    ON plugin_events (type);
