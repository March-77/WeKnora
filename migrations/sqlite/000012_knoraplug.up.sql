-- SQLite mirror of versioned/000085_knoraplug.up.sql.

CREATE TABLE IF NOT EXISTS plugin_catalog (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    plugin_id VARCHAR(255) NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    api_version VARCHAR(64) NOT NULL,
    kind VARCHAR(64) NOT NULL,
    connector_type VARCHAR(64) NOT NULL DEFAULT '',
    name VARCHAR(255) NOT NULL,
    version VARCHAR(64) NOT NULL,
    image VARCHAR(1024) NOT NULL,
    image_digest VARCHAR(255) NOT NULL,
    manifest_digest VARCHAR(255) NOT NULL DEFAULT '',
    entrypoint VARCHAR(1024) NOT NULL DEFAULT '',
    manifest TEXT NOT NULL DEFAULT '{}',
    config_schema TEXT NOT NULL DEFAULT '{}',
    created_by VARCHAR(36) NOT NULL DEFAULT '',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (plugin_id, revision)
);

CREATE INDEX IF NOT EXISTS idx_plugin_catalog_plugin_created
    ON plugin_catalog (plugin_id, created_at DESC);

CREATE TABLE IF NOT EXISTS plugin_instances (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    plugin_id VARCHAR(255) NOT NULL,
    name VARCHAR(255) NOT NULL,
    catalog_revision INTEGER NOT NULL CHECK (catalog_revision > 0),
    active_digest VARCHAR(255) NOT NULL,
    previous_catalog_revision INTEGER,
    previous_digest VARCHAR(255) NOT NULL DEFAULT '',
    state VARCHAR(32) NOT NULL DEFAULT 'installed',
    config TEXT NOT NULL DEFAULT '{}',
    status_message TEXT NOT NULL DEFAULT '',
    runtime_ref VARCHAR(512) NOT NULL DEFAULT '',
    node_id VARCHAR(255) NOT NULL DEFAULT '',
    generation INTEGER NOT NULL DEFAULT 1 CHECK (generation > 0),
    observed_generation INTEGER NOT NULL DEFAULT 0 CHECK (observed_generation >= 0),
    last_health_at DATETIME,
    started_at DATETIME,
    stopped_at DATETIME,
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    UNIQUE (tenant_id, plugin_id),
    UNIQUE (tenant_id, name),
    FOREIGN KEY (plugin_id, catalog_revision)
        REFERENCES plugin_catalog (plugin_id, revision)
        ON UPDATE RESTRICT ON DELETE RESTRICT
);

CREATE INDEX IF NOT EXISTS idx_plugin_instances_tenant_state
    ON plugin_instances (tenant_id, state);

CREATE TABLE IF NOT EXISTS plugin_events (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    tenant_id INTEGER NOT NULL,
    instance_id VARCHAR(36) NOT NULL DEFAULT '',
    plugin_id VARCHAR(255) NOT NULL DEFAULT '',
    catalog_revision INTEGER NOT NULL DEFAULT 0,
    image_digest VARCHAR(255) NOT NULL DEFAULT '',
    type VARCHAR(64) NOT NULL,
    outcome VARCHAR(16) NOT NULL DEFAULT 'success',
    actor_user_id VARCHAR(36) NOT NULL DEFAULT '',
    message TEXT NOT NULL DEFAULT '',
    details TEXT NOT NULL DEFAULT '{}',
    created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_plugin_events_tenant_cursor
    ON plugin_events (tenant_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_events_instance_cursor
    ON plugin_events (tenant_id, instance_id, id);
CREATE INDEX IF NOT EXISTS idx_plugin_events_plugin
    ON plugin_events (plugin_id);
CREATE INDEX IF NOT EXISTS idx_plugin_events_type
    ON plugin_events (type);
