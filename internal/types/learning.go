package types

import "time"

const (
	LearningAlgorithmVersion = "learning-graph/v2"

	LearningNodeStatusUnknown   = "unknown"
	LearningNodeStatusLearning  = "learning"
	LearningNodeStatusMastered  = "mastered"
	LearningNodeStatusBlindSpot = "blind_spot"

	LearningEvidenceDirectionPositive = "positive"
	LearningEvidenceDirectionNegative = "negative"
	LearningEvidenceDirectionNeutral  = "neutral"

	LearningEvidenceTypeDocumentView       = "document_view"
	LearningEvidenceTypeRecommendationOpen = "recommendation_open"
	LearningEvidenceTypeSourceUsed         = "source_used"
	LearningEvidenceTypeQuizAnswer         = "quiz_answer"
	LearningEvidenceTypeExplanation        = "explanation"
	LearningEvidenceTypeSelfAssessment     = "self_assessment"

	LearningMappingMethodExactSource = "exact_source"
	LearningMappingMethodWikiSource  = "wiki_source"
	LearningMappingMethodSemantic    = "semantic"
	LearningMappingMethodUnmapped    = "unmapped"

	LearningRecommendationStatusPending       = "pending"
	LearningRecommendationStatusAccepted      = "accepted"
	LearningRecommendationStatusLater         = "later"
	LearningRecommendationStatusDismissed     = "dismissed"
	LearningRecommendationStatusNotInterested = "not_interested"
	LearningRecommendationStatusCompleted     = "completed"

	LearningSessionStatusActive    = "active"
	LearningSessionStatusCompleted = "completed"
	LearningSessionStatusAbandoned = "abandoned"
)

// LearningProfileRecord is the durable generation barrier for one principal's
// learning profile in one knowledge base. Generation is incremented on clear;
// asynchronous writes carrying an older generation must be rejected.
type LearningProfileRecord struct {
	ID               string     `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID         uint64     `json:"-" gorm:"not null;uniqueIndex:idx_lrn_profile_scope,priority:1"`
	SubjectID        string     `json:"-" gorm:"type:varchar(512);not null;uniqueIndex:idx_lrn_profile_scope,priority:2"`
	KnowledgeBaseID  string     `json:"knowledge_base_id" gorm:"type:varchar(36);not null;uniqueIndex:idx_lrn_profile_scope,priority:3"`
	Generation       int64      `json:"generation" gorm:"not null;default:1"`
	StateRevision    int64      `json:"state_revision" gorm:"not null;default:0"`
	AlgorithmVersion string     `json:"algorithm_version" gorm:"type:varchar(64);not null;default:'learning-graph/v2'"`
	ClearedAt        *time.Time `json:"cleared_at,omitempty"`
	CreatedAt        time.Time  `json:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at"`
}

func (LearningProfileRecord) TableName() string { return "learning_profiles" }

// LearningNodeState is a materialized Beta posterior for one Wiki node.
// Evidence remains the source of truth and can deterministically rebuild it.
type LearningNodeState struct {
	ID                string     `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID          uint64     `json:"-" gorm:"not null;uniqueIndex:idx_lrn_state_scope,priority:1"`
	SubjectID         string     `json:"-" gorm:"type:varchar(512);not null;uniqueIndex:idx_lrn_state_scope,priority:2"`
	KnowledgeBaseID   string     `json:"knowledge_base_id" gorm:"type:varchar(36);not null;uniqueIndex:idx_lrn_state_scope,priority:3"`
	NodeSlug          string     `json:"node_slug" gorm:"type:varchar(255);not null;uniqueIndex:idx_lrn_state_scope,priority:4"`
	Alpha             float64    `json:"alpha" gorm:"not null;default:1"`
	Beta              float64    `json:"beta" gorm:"not null;default:1"`
	Mastery           float64    `json:"mastery" gorm:"not null;default:0.5"`
	Confidence        float64    `json:"confidence" gorm:"not null;default:0"`
	Status            string     `json:"status" gorm:"type:varchar(24);not null;default:'unknown'"`
	EvidenceCount     int        `json:"evidence_count" gorm:"not null;default:0"`
	LastEvidenceAt    *time.Time `json:"last_evidence_at,omitempty"`
	AlgorithmVersion  string     `json:"algorithm_version" gorm:"type:varchar(64);not null;default:'learning-graph/v2'"`
	ProfileGeneration int64      `json:"profile_generation" gorm:"not null;default:1"`
	StateRevision     int64      `json:"state_revision" gorm:"not null;default:0"`
	RecomputedAt      time.Time  `json:"recomputed_at"`
	CreatedAt         time.Time  `json:"created_at"`
	UpdatedAt         time.Time  `json:"updated_at"`
}

func (LearningNodeState) TableName() string { return "learning_node_states" }

// LearningEvidence is an immutable, idempotent observation used to compute a
// node's posterior. Direction, weight and mapping fields are server-derived;
// public request DTOs intentionally omit them.
type LearningEvidence struct {
	ID                string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID          uint64    `json:"-" gorm:"not null;uniqueIndex:idx_lrn_evidence_fp,priority:1;index:idx_lrn_evidence_node,priority:1"`
	SubjectID         string    `json:"-" gorm:"type:varchar(512);not null;uniqueIndex:idx_lrn_evidence_fp,priority:2;index:idx_lrn_evidence_node,priority:2"`
	KnowledgeBaseID   string    `json:"knowledge_base_id" gorm:"type:varchar(36);not null;uniqueIndex:idx_lrn_evidence_fp,priority:3;index:idx_lrn_evidence_node,priority:3"`
	NodeSlug          string    `json:"node_slug,omitempty" gorm:"type:varchar(255);not null;default:'';index:idx_lrn_evidence_node,priority:4"`
	EvidenceType      string    `json:"evidence_type" gorm:"type:varchar(48);not null"`
	Direction         string    `json:"direction" gorm:"type:varchar(16);not null"`
	Weight            float64   `json:"weight" gorm:"not null"`
	MappingMethod     string    `json:"mapping_method" gorm:"type:varchar(32);not null;default:'unmapped'"`
	MappingScore      float64   `json:"mapping_score" gorm:"not null;default:0"`
	MappingVersion    string    `json:"mapping_version" gorm:"type:varchar(64);not null;default:''"`
	OccurredAt        time.Time `json:"occurred_at" gorm:"not null;index:idx_lrn_evidence_node,priority:5"`
	HalfLifeDays      float64   `json:"half_life_days" gorm:"not null"`
	SourceRef         string    `json:"source_ref,omitempty" gorm:"type:varchar(512);not null;default:''"`
	Fingerprint       string    `json:"fingerprint" gorm:"type:varchar(64);not null;uniqueIndex:idx_lrn_evidence_fp,priority:4"`
	Details           JSON      `json:"details,omitempty" gorm:"type:json"`
	ProfileGeneration int64     `json:"profile_generation" gorm:"not null;default:1"`
	CreatedAt         time.Time `json:"created_at"`
	UpdatedAt         time.Time `json:"updated_at"`
}

func (LearningEvidence) TableName() string { return "learning_evidence" }

// LearningEvidenceTombstone retains only identifiers for deleted evidence so
// retries and detached jobs cannot recreate data a user deliberately cleared.
type LearningEvidenceTombstone struct {
	ID                string    `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID          uint64    `json:"-" gorm:"not null;uniqueIndex:idx_lrn_tombstone_fp,priority:1"`
	SubjectID         string    `json:"-" gorm:"type:varchar(512);not null;uniqueIndex:idx_lrn_tombstone_fp,priority:2"`
	KnowledgeBaseID   string    `json:"knowledge_base_id" gorm:"type:varchar(36);not null;uniqueIndex:idx_lrn_tombstone_fp,priority:3"`
	EvidenceID        string    `json:"evidence_id" gorm:"type:varchar(36);not null;default:''"`
	Fingerprint       string    `json:"fingerprint" gorm:"type:varchar(64);not null;uniqueIndex:idx_lrn_tombstone_fp,priority:4"`
	ProfileGeneration int64     `json:"profile_generation" gorm:"not null"`
	Reason            string    `json:"reason,omitempty" gorm:"type:varchar(64);not null;default:''"`
	CreatedAt         time.Time `json:"created_at"`
}

func (LearningEvidenceTombstone) TableName() string { return "learning_evidence_tombstones" }

// LearningRecommendation stores both the final rank and its six explainable
// factors so the UI never has to reverse-engineer a score.
type LearningRecommendation struct {
	ID                    string      `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID              uint64      `json:"-" gorm:"not null;index:idx_lrn_rec_scope,priority:1"`
	SubjectID             string      `json:"-" gorm:"type:varchar(512);not null;index:idx_lrn_rec_scope,priority:2"`
	KnowledgeBaseID       string      `json:"knowledge_base_id" gorm:"type:varchar(36);not null;index:idx_lrn_rec_scope,priority:3"`
	NodeSlug              string      `json:"node_slug" gorm:"type:varchar(255);not null"`
	Title                 string      `json:"title" gorm:"type:varchar(512);not null;default:''"`
	BatchID               string      `json:"batch_id" gorm:"type:varchar(36);not null;default:''"`
	Rank                  int         `json:"rank" gorm:"not null;index:idx_lrn_rec_scope,priority:5"`
	Score                 float64     `json:"score" gorm:"not null"`
	PrerequisiteReadiness float64     `json:"prerequisite_readiness" gorm:"not null"`
	MasteryGap            float64     `json:"mastery_gap" gorm:"not null"`
	GraphImportance       float64     `json:"graph_importance" gorm:"not null"`
	InterestAffinity      float64     `json:"interest_affinity" gorm:"not null"`
	DifficultyFit         float64     `json:"difficulty_fit" gorm:"not null"`
	Novelty               float64     `json:"novelty" gorm:"not null"`
	Explanation           string      `json:"explanation" gorm:"type:text;not null;default:''"`
	ReasonCodes           StringArray `json:"reason_codes" gorm:"type:json;not null;default:'[]'"`
	Status                string      `json:"status" gorm:"type:varchar(24);not null;default:'pending';index:idx_lrn_rec_scope,priority:4"`
	Feedback              JSON        `json:"feedback,omitempty" gorm:"type:json"`
	AlgorithmVersion      string      `json:"algorithm_version" gorm:"type:varchar(64);not null;default:'learning-graph/v2'"`
	StateRevision         int64       `json:"state_revision" gorm:"not null;default:0"`
	ProfileGeneration     int64       `json:"profile_generation" gorm:"not null;default:1"`
	GeneratedAt           time.Time   `json:"generated_at" gorm:"not null"`
	ExpiresAt             *time.Time  `json:"expires_at,omitempty"`
	RespondedAt           *time.Time  `json:"responded_at,omitempty"`
	CreatedAt             time.Time   `json:"created_at"`
	UpdatedAt             time.Time   `json:"updated_at"`
}

func (LearningRecommendation) TableName() string { return "learning_recommendations" }

// LearningSession is one guided-learning attempt for a recommended Wiki node.
type LearningSession struct {
	ID                string      `json:"id" gorm:"type:varchar(36);primaryKey"`
	TenantID          uint64      `json:"-" gorm:"not null;index:idx_lrn_session_scope,priority:1"`
	SubjectID         string      `json:"-" gorm:"type:varchar(512);not null;index:idx_lrn_session_scope,priority:2"`
	KnowledgeBaseID   string      `json:"knowledge_base_id" gorm:"type:varchar(36);not null;index:idx_lrn_session_scope,priority:3"`
	NodeSlug          string      `json:"node_slug" gorm:"type:varchar(255);not null"`
	RecommendationID  string      `json:"recommendation_id,omitempty" gorm:"type:varchar(36);not null;default:''"`
	SourceMaterial    string      `json:"source_material" gorm:"type:text;not null;default:''"`
	KeyPoints         StringArray `json:"key_points" gorm:"type:json;not null;default:'[]'"`
	Assessment        JSON        `json:"-" gorm:"type:json"` // Immutable authored quiz, including server-only answer key.
	Response          string      `json:"response,omitempty" gorm:"type:text;not null;default:''"`
	Rubric            JSON        `json:"rubric,omitempty" gorm:"type:json"`
	Status            string      `json:"status" gorm:"type:varchar(24);not null;default:'active';index:idx_lrn_session_scope,priority:4"`
	ProfileGeneration int64       `json:"profile_generation" gorm:"not null;default:1"`
	CompletedAt       *time.Time  `json:"completed_at,omitempty"`
	CreatedAt         time.Time   `json:"created_at" gorm:"index:idx_lrn_session_scope,priority:5"`
	UpdatedAt         time.Time   `json:"updated_at"`
}

func (LearningSession) TableName() string { return "learning_sessions" }

// LearningEvidenceInput is the untrusted write DTO. Scoring, direction,
// mapping confidence and profile scope are deliberately server-owned.
type LearningEvidenceInput struct {
	NodeSlug       string    `json:"node_slug,omitempty"`
	EvidenceType   string    `json:"evidence_type" binding:"required"`
	OccurredAt     time.Time `json:"occurred_at,omitempty"`
	SourceRef      string    `json:"source_ref,omitempty"`
	IdempotencyKey string    `json:"idempotency_key,omitempty"`
	Details        JSON      `json:"details,omitempty"`
}

type LearningEvidenceList struct {
	Data   []*LearningEvidence `json:"data"`
	Total  int64               `json:"total"`
	Limit  int                 `json:"limit"`
	Offset int                 `json:"offset"`
}

type LearningProfileSummary struct {
	TotalNodes        int     `json:"total"`
	MappedNodes       int     `json:"mapped"`
	UnknownCount      int     `json:"unknown"`
	LearningCount     int     `json:"learning"`
	MasteredCount     int     `json:"mastered"`
	BlindSpotCount    int     `json:"blind_spot"`
	UnmappedEvidence  int     `json:"unmapped"`
	AverageMastery    float64 `json:"average_mastery"`
	AverageConfidence float64 `json:"average_confidence"`
}

type LearningProfileView struct {
	KnowledgeBaseID  string                 `json:"knowledge_base_id"`
	AlgorithmVersion string                 `json:"algorithm_version"`
	States           []*LearningNodeState   `json:"states"`
	Summary          LearningProfileSummary `json:"summary"`
	UpdatedAt        time.Time              `json:"updated_at"`
	Profile          *LearningProfileRecord `json:"profile,omitempty"`
}

type LearningRecordResult struct {
	Evidence *LearningEvidence  `json:"evidence,omitempty"`
	State    *LearningNodeState `json:"state,omitempty"`
	Created  bool               `json:"created"`
}

type LearningSyncResult struct {
	Profile    *LearningProfileRecord `json:"profile,omitempty"`
	Imported   int                    `json:"imported"`
	Skipped    int                    `json:"skipped"`
	Unmapped   int                    `json:"unmapped"`
	Recomputed int                    `json:"recomputed"`
}

type LearningRecommendationFeedbackResult struct {
	Recommendation *LearningRecommendation `json:"recommendation"`
	StateRevision  int64                   `json:"state_revision"`
}

type LearningSessionResult struct {
	Session  *LearningSession   `json:"session"`
	Evidence *LearningEvidence  `json:"evidence,omitempty"`
	State    *LearningNodeState `json:"state,omitempty"`
}

type LearningRubricResult struct {
	Score            float64     `json:"score"`
	MaxScore         float64     `json:"max_score"`
	Coverage         float64     `json:"coverage"`
	MatchedKeyPoints StringArray `json:"matched_key_points"`
	MissingKeyPoints StringArray `json:"missing_key_points"`
	Feedback         string      `json:"feedback,omitempty"`
	ReasonCodes      StringArray `json:"reason_codes,omitempty"`
	Version          string      `json:"version"`
}

// LearningSessionView enriches the persisted session with live Wiki display
// data. It is intentionally not a GORM model: titles, excerpts and source
// references must be permission-checked and refreshed at read time.
type LearningSessionView struct {
	ID                string      `json:"id"`
	KnowledgeBaseID   string      `json:"knowledge_base_id"`
	NodeSlug          string      `json:"node_slug"`
	NodeTitle         string      `json:"node_title"`
	RecommendationID  string      `json:"recommendation_id,omitempty"`
	MaterialExcerpt   string      `json:"material_excerpt"`
	SourceRefs        StringArray `json:"source_refs"`
	KeyPoints         StringArray `json:"key_points"`
	Prompt            string      `json:"prompt"`
	Assessment        JSON        `json:"-" gorm:"type:json"` // Immutable authored quiz, including server-only answer key.
	Response          string      `json:"response,omitempty"`
	Rubric            JSON        `json:"rubric,omitempty"`
	Status            string      `json:"status"`
	ProfileGeneration int64       `json:"profile_generation"`
	CompletedAt       *time.Time  `json:"completed_at,omitempty"`
	CreatedAt         time.Time   `json:"created_at"`
	UpdatedAt         time.Time   `json:"updated_at"`
}

type LearningProfileExport struct {
	ExportedAt      time.Time                    `json:"exported_at"`
	Profile         *LearningProfileRecord       `json:"profile,omitempty"`
	States          []*LearningNodeState         `json:"states"`
	Evidence        []*LearningEvidence          `json:"evidence"`
	Tombstones      []*LearningEvidenceTombstone `json:"tombstones"`
	Recommendations []*LearningRecommendation    `json:"recommendations"`
	Sessions        []*LearningSession           `json:"sessions"`
}

type LearningClearResult struct {
	KnowledgeBaseID        string    `json:"knowledge_base_id"`
	Generation             int64     `json:"generation"`
	ClearedAt              time.Time `json:"cleared_at"`
	DeletedEvidence        int64     `json:"deleted_evidence"`
	DeletedStates          int64     `json:"deleted_states"`
	DeletedRecommendations int64     `json:"deleted_recommendations"`
	DeletedSessions        int64     `json:"deleted_sessions"`
}
