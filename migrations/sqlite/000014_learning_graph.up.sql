-- Topic 4: personal Learning Graph for WeKnora Lite.
-- IDs are generated in Go and JSON values are stored as canonical text.

CREATE TABLE IF NOT EXISTS learning_profiles (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    generation INTEGER NOT NULL DEFAULT 1,
    state_revision INTEGER NOT NULL DEFAULT 0,
    algorithm_version VARCHAR(64) NOT NULL DEFAULT 'learning-graph/v2',
    cleared_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_profile_scope
    ON learning_profiles (tenant_id, subject_id, knowledge_base_id);

CREATE TABLE IF NOT EXISTS learning_node_states (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL,
    alpha REAL NOT NULL DEFAULT 1,
    beta REAL NOT NULL DEFAULT 1,
    mastery REAL NOT NULL DEFAULT 0.5,
    confidence REAL NOT NULL DEFAULT 0,
    status VARCHAR(24) NOT NULL DEFAULT 'unknown',
    evidence_count INTEGER NOT NULL DEFAULT 0,
    last_evidence_at DATETIME,
    algorithm_version VARCHAR(64) NOT NULL DEFAULT 'learning-graph/v2',
    profile_generation INTEGER NOT NULL DEFAULT 1,
    state_revision INTEGER NOT NULL DEFAULT 0,
    recomputed_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_state_scope
    ON learning_node_states (tenant_id, subject_id, knowledge_base_id, node_slug);

CREATE TABLE IF NOT EXISTS learning_evidence (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL DEFAULT '',
    evidence_type VARCHAR(48) NOT NULL,
    direction VARCHAR(16) NOT NULL,
    weight REAL NOT NULL,
    mapping_method VARCHAR(32) NOT NULL DEFAULT 'unmapped',
    mapping_score REAL NOT NULL DEFAULT 0,
    mapping_version VARCHAR(64) NOT NULL DEFAULT '',
    occurred_at DATETIME NOT NULL,
    half_life_days REAL NOT NULL,
    source_ref VARCHAR(512) NOT NULL DEFAULT '',
    fingerprint VARCHAR(64) NOT NULL,
    details TEXT,
    profile_generation INTEGER NOT NULL DEFAULT 1,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_evidence_fp
    ON learning_evidence (tenant_id, subject_id, knowledge_base_id, fingerprint);
CREATE INDEX IF NOT EXISTS idx_lrn_evidence_node
    ON learning_evidence (tenant_id, subject_id, knowledge_base_id, node_slug, occurred_at);

CREATE TABLE IF NOT EXISTS learning_evidence_tombstones (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    evidence_id VARCHAR(36) NOT NULL DEFAULT '',
    fingerprint VARCHAR(64) NOT NULL,
    profile_generation INTEGER NOT NULL,
    reason VARCHAR(64) NOT NULL DEFAULT '',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_tombstone_fp
    ON learning_evidence_tombstones (tenant_id, subject_id, knowledge_base_id, fingerprint);

CREATE TABLE IF NOT EXISTS learning_recommendations (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL,
    title VARCHAR(512) NOT NULL DEFAULT '',
    batch_id VARCHAR(36) NOT NULL DEFAULT '',
    rank INTEGER NOT NULL,
    score REAL NOT NULL,
    prerequisite_readiness REAL NOT NULL,
    mastery_gap REAL NOT NULL,
    graph_importance REAL NOT NULL,
    interest_affinity REAL NOT NULL,
    difficulty_fit REAL NOT NULL,
    novelty REAL NOT NULL,
    explanation TEXT NOT NULL DEFAULT '',
    reason_codes TEXT NOT NULL DEFAULT '[]',
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    feedback TEXT,
    algorithm_version VARCHAR(64) NOT NULL DEFAULT 'learning-graph/v2',
    state_revision INTEGER NOT NULL DEFAULT 0,
    profile_generation INTEGER NOT NULL DEFAULT 1,
    generated_at DATETIME NOT NULL,
    expires_at DATETIME,
    responded_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_lrn_rec_scope
    ON learning_recommendations (tenant_id, subject_id, knowledge_base_id, status, rank);

CREATE TABLE IF NOT EXISTS learning_sessions (
    id VARCHAR(36) PRIMARY KEY,
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL,
    recommendation_id VARCHAR(36) NOT NULL DEFAULT '',
    source_material TEXT NOT NULL DEFAULT '',
    key_points TEXT NOT NULL DEFAULT '[]',
    response TEXT NOT NULL DEFAULT '',
    rubric TEXT,
    assessment TEXT,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    profile_generation INTEGER NOT NULL DEFAULT 1,
    completed_at DATETIME,
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
    updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_lrn_session_scope
    ON learning_sessions (tenant_id, subject_id, knowledge_base_id, status, created_at);
