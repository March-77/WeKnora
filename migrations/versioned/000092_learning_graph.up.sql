-- Topic 4: personal Learning Graph over Wiki pages.
-- Every row is isolated by the immutable caller workspace, terminal principal
-- and knowledge base. IDs are generated in Go; PostgreSQL defaults remain a
-- defensive convenience for administrative imports.

CREATE TABLE IF NOT EXISTS learning_profiles (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    generation BIGINT NOT NULL DEFAULT 1,
    state_revision BIGINT NOT NULL DEFAULT 0,
    algorithm_version VARCHAR(64) NOT NULL DEFAULT 'learning-graph/v2',
    cleared_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_profile_scope
    ON learning_profiles (tenant_id, subject_id, knowledge_base_id);

CREATE TABLE IF NOT EXISTS learning_node_states (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL,
    alpha DOUBLE PRECISION NOT NULL DEFAULT 1,
    beta DOUBLE PRECISION NOT NULL DEFAULT 1,
    mastery DOUBLE PRECISION NOT NULL DEFAULT 0.5,
    confidence DOUBLE PRECISION NOT NULL DEFAULT 0,
    status VARCHAR(24) NOT NULL DEFAULT 'unknown',
    evidence_count INTEGER NOT NULL DEFAULT 0,
    last_evidence_at TIMESTAMP WITH TIME ZONE,
    algorithm_version VARCHAR(64) NOT NULL DEFAULT 'learning-graph/v2',
    profile_generation BIGINT NOT NULL DEFAULT 1,
    state_revision BIGINT NOT NULL DEFAULT 0,
    recomputed_at TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT CURRENT_TIMESTAMP,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_state_scope
    ON learning_node_states (tenant_id, subject_id, knowledge_base_id, node_slug);

CREATE TABLE IF NOT EXISTS learning_evidence (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    -- Empty means the observation was intentionally retained as unmapped.
    node_slug VARCHAR(255) NOT NULL DEFAULT '',
    evidence_type VARCHAR(48) NOT NULL,
    direction VARCHAR(16) NOT NULL,
    weight DOUBLE PRECISION NOT NULL,
    mapping_method VARCHAR(32) NOT NULL DEFAULT 'unmapped',
    mapping_score DOUBLE PRECISION NOT NULL DEFAULT 0,
    mapping_version VARCHAR(64) NOT NULL DEFAULT '',
    occurred_at TIMESTAMP WITH TIME ZONE NOT NULL,
    half_life_days DOUBLE PRECISION NOT NULL,
    source_ref VARCHAR(512) NOT NULL DEFAULT '',
    fingerprint VARCHAR(64) NOT NULL,
    details JSONB,
    profile_generation BIGINT NOT NULL DEFAULT 1,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_evidence_fp
    ON learning_evidence (tenant_id, subject_id, knowledge_base_id, fingerprint);
CREATE INDEX IF NOT EXISTS idx_lrn_evidence_node
    ON learning_evidence (tenant_id, subject_id, knowledge_base_id, node_slug, occurred_at);

-- Content-free delete marker. It is deliberately retained across profile
-- generations so a retry of an old event cannot resurrect deleted learning.
CREATE TABLE IF NOT EXISTS learning_evidence_tombstones (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    evidence_id VARCHAR(36) NOT NULL DEFAULT '',
    fingerprint VARCHAR(64) NOT NULL,
    profile_generation BIGINT NOT NULL,
    reason VARCHAR(64) NOT NULL DEFAULT '',
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_lrn_tombstone_fp
    ON learning_evidence_tombstones (tenant_id, subject_id, knowledge_base_id, fingerprint);

CREATE TABLE IF NOT EXISTS learning_recommendations (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL,
    title VARCHAR(512) NOT NULL DEFAULT '',
    batch_id VARCHAR(36) NOT NULL DEFAULT '',
    rank INTEGER NOT NULL,
    score DOUBLE PRECISION NOT NULL,
    prerequisite_readiness DOUBLE PRECISION NOT NULL,
    mastery_gap DOUBLE PRECISION NOT NULL,
    graph_importance DOUBLE PRECISION NOT NULL,
    interest_affinity DOUBLE PRECISION NOT NULL,
    difficulty_fit DOUBLE PRECISION NOT NULL,
    novelty DOUBLE PRECISION NOT NULL,
    explanation TEXT NOT NULL DEFAULT '',
    reason_codes JSONB NOT NULL DEFAULT '[]',
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    feedback JSONB,
    algorithm_version VARCHAR(64) NOT NULL DEFAULT 'learning-graph/v2',
    state_revision BIGINT NOT NULL DEFAULT 0,
    profile_generation BIGINT NOT NULL DEFAULT 1,
    generated_at TIMESTAMP WITH TIME ZONE NOT NULL,
    expires_at TIMESTAMP WITH TIME ZONE,
    responded_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_lrn_rec_scope
    ON learning_recommendations (tenant_id, subject_id, knowledge_base_id, status, rank);

CREATE TABLE IF NOT EXISTS learning_sessions (
    id VARCHAR(36) PRIMARY KEY DEFAULT uuid_generate_v4(),
    tenant_id INTEGER NOT NULL,
    subject_id VARCHAR(512) NOT NULL,
    knowledge_base_id VARCHAR(36) NOT NULL,
    node_slug VARCHAR(255) NOT NULL,
    recommendation_id VARCHAR(36) NOT NULL DEFAULT '',
    source_material TEXT NOT NULL DEFAULT '',
    key_points JSONB NOT NULL DEFAULT '[]',
    response TEXT NOT NULL DEFAULT '',
    rubric JSONB,
    assessment JSONB,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    profile_generation BIGINT NOT NULL DEFAULT 1,
    completed_at TIMESTAMP WITH TIME ZONE,
    created_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMP WITH TIME ZONE DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_lrn_session_scope
    ON learning_sessions (tenant_id, subject_id, knowledge_base_id, status, created_at);
