package learning

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

const (
	feedbackMastered       = "mastered"
	feedbackLater          = "later"
	feedbackNotInterested  = "not_interested"
	feedbackStart          = "start"
	maxRecommendationLimit = 20
	recommendationCooldown = 24 * time.Hour
)

type pageLearningMetadata struct {
	Prerequisites []string
	Difficulty    float64
	KeyPoints     []string
	Invalid       bool
}

func parsePageLearningMetadata(page *types.WikiPage) pageLearningMetadata {
	metadata := pageLearningMetadata{Difficulty: 3}
	if page == nil || len(page.PageMetadata) == 0 {
		return metadata
	}
	root, err := page.PageMetadata.Map()
	if err != nil {
		return metadata
	}
	learningMap := root
	if nested, ok := root["learning"].(map[string]any); ok {
		learningMap = nested
	}
	if rawVersion, present := learningMap["schema_version"]; present {
		version, ok := numberValue(rawVersion)
		if !ok || version != 1 {
			metadata.Invalid = true
			return metadata
		}
	}
	metadata.Prerequisites = stringValues(learningMap["prerequisite_slugs"])
	if len(metadata.Prerequisites) == 0 {
		metadata.Prerequisites = stringValues(learningMap["prerequisites"])
	}
	metadata.KeyPoints = stringValues(learningMap["key_points"])
	if difficulty, ok := numberValue(learningMap["difficulty"]); ok && difficulty >= 1 && difficulty <= 5 {
		metadata.Difficulty = difficulty
	}
	return metadata
}

func stringValues(value any) []string {
	var raw []any
	switch typed := value.(type) {
	case []any:
		raw = typed
	case []string:
		result := make([]string, 0, len(typed))
		for _, item := range typed {
			if item = strings.TrimSpace(item); item != "" {
				result = append(result, item)
			}
		}
		return deduplicateStrings(result)
	case string:
		if strings.TrimSpace(typed) != "" {
			return []string{strings.TrimSpace(typed)}
		}
		return nil
	default:
		return nil
	}
	result := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			if text = strings.TrimSpace(text); text != "" {
				result = append(result, text)
			}
		}
	}
	return deduplicateStrings(result)
}

func deduplicateStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}

func numberValue(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, finite(typed)
	case float32:
		return float64(typed), finite(float64(typed))
	case int:
		return float64(typed), true
	case int64:
		return float64(typed), true
	default:
		return 0, false
	}
}

func (s *Service) Recommendations(
	ctx context.Context, knowledgeBaseID string, limit int,
) ([]*types.LearningRecommendation, error) {
	if limit <= 0 {
		limit = 5
	}
	if limit > maxRecommendationLimit {
		limit = maxRecommendationLimit
	}
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	profile, err := s.repo.EnsureProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	pages, err := s.wiki.ListAllPages(ctx, kbID)
	if err != nil {
		return nil, err
	}
	currentView, err := s.GetProfile(ctx, kbID)
	if err != nil {
		return nil, err
	}
	evidence, err := s.repo.ListAllEvidence(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	existing, err := s.repo.ListAllRecommendations(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}

	stateMap := make(map[string]RecommendationState, len(currentView.States))
	for _, state := range currentView.States {
		if state != nil {
			stateMap[state.NodeSlug] = RecommendationState{
				Mastery: state.Mastery, Confidence: state.Confidence, Status: state.Status,
			}
		}
	}
	excluded := make(map[string]struct{})
	evaluationTime := s.now()
	for _, recommendation := range existing {
		if recommendation == nil {
			continue
		}
		switch recommendation.Status {
		case types.LearningRecommendationStatusDismissed,
			types.LearningRecommendationStatusNotInterested:
			excluded[recommendation.NodeSlug] = struct{}{}
		case types.LearningRecommendationStatusLater, types.LearningRecommendationStatusCompleted:
			if recommendation.RespondedAt != nil &&
				evaluationTime.Sub(*recommendation.RespondedAt) < recommendationCooldown {
				excluded[recommendation.NodeSlug] = struct{}{}
			}
		}
	}
	evidenceCount := make(map[string]int)
	for _, item := range evidence {
		if item != nil && item.NodeSlug != "" {
			evidenceCount[item.NodeSlug]++
		}
	}
	interests := []string(nil)
	if s.memory != nil {
		interests = s.memory.RetrievalContextFor(learningMemoryContext(ctx)).Interests
	}
	candidates := make([]RecommendationCandidate, 0, len(pages))
	pageBySlug := make(map[string]*types.WikiPage, len(pages))
	metadataBySlug := make(map[string]pageLearningMetadata, len(pages))
	for _, page := range pages {
		if !learningPage(page) {
			continue
		}
		pageBySlug[page.Slug] = page
		metadata := parsePageLearningMetadata(page)
		metadataBySlug[page.Slug] = metadata
		branch := page.PageType
		if len(page.CategoryPath) > 0 && strings.TrimSpace(page.CategoryPath[0]) != "" {
			branch = page.CategoryPath[0]
		}
		candidates = append(candidates, RecommendationCandidate{
			NodeSlug:      page.Slug,
			Title:         page.Title,
			PageType:      page.PageType,
			Branch:        branch,
			Prerequisites: metadata.Prerequisites,
			LinkCount:     len(page.InLinks) + len(page.OutLinks),
			Difficulty:    metadata.Difficulty,
			Interest:      interestAffinity(page, interests),
			Novelty:       math.Max(0.2, 1/(1+0.2*float64(evidenceCount[page.Slug]))),
		})
	}
	for slug := range invalidPrerequisiteNodes(pageBySlug, metadataBySlug) {
		excluded[slug] = struct{}{}
	}
	ranked := RankRecommendations(candidates, stateMap, excluded, limit)
	batchID := uuid.NewString()
	generatedAt := evaluationTime
	expiresAt := generatedAt.Add(24 * time.Hour)
	rows := make([]*types.LearningRecommendation, 0, len(ranked))
	for index, item := range ranked {
		page := pageBySlug[item.NodeSlug]
		recommendation := &types.LearningRecommendation{
			ID:                    uuid.NewString(),
			KnowledgeBaseID:       kbID,
			NodeSlug:              item.NodeSlug,
			Title:                 item.Title,
			BatchID:               batchID,
			Rank:                  index + 1,
			Score:                 item.Score,
			PrerequisiteReadiness: item.PrerequisiteReadiness,
			MasteryGap:            item.MasteryGap,
			GraphImportance:       item.GraphImportance,
			InterestAffinity:      item.InterestAffinity,
			DifficultyFit:         item.DifficultyFit,
			Novelty:               item.Novelty,
			Explanation:           recommendationExplanation(item, page),
			ReasonCodes:           types.StringArray(item.Reasons),
			Status:                types.LearningRecommendationStatusPending,
			AlgorithmVersion:      AlgorithmVersion,
			StateRevision:         profile.StateRevision,
			ProfileGeneration:     profile.Generation,
			GeneratedAt:           generatedAt,
			ExpiresAt:             &expiresAt,
		}
		rows = append(rows, recommendation)
	}
	if err = s.repo.ReplaceRecommendations(ctx, scope, kbID, rows); err != nil {
		return nil, err
	}
	listed, err := s.repo.ListRecommendations(ctx, scope, kbID, limit)
	if err != nil {
		return nil, err
	}
	if listed == nil {
		listed = []*types.LearningRecommendation{}
	}
	return listed, nil
}

// invalidPrerequisiteNodes returns every node whose prerequisite contract is
// unsafe to evaluate: unsupported metadata, self/missing/archived references,
// a cycle, or a dependency on another invalid prerequisite chain. These are
// hard exclusions, independent of the current mastery snapshot.
func invalidPrerequisiteNodes(
	pages map[string]*types.WikiPage,
	metadata map[string]pageLearningMetadata,
) map[string]struct{} {
	invalid := make(map[string]struct{})
	for slug := range pages {
		meta := metadata[slug]
		if meta.Invalid {
			invalid[slug] = struct{}{}
			continue
		}
		for _, prerequisite := range meta.Prerequisites {
			page, exists := pages[prerequisite]
			if prerequisite == slug || !exists || page == nil || page.Status == types.WikiPageStatusArchived {
				invalid[slug] = struct{}{}
				break
			}
		}
	}

	const (
		unseen = iota
		visiting
		done
	)
	visitState := make(map[string]int, len(pages))
	stack := make([]string, 0, len(pages))
	var visit func(string)
	visit = func(slug string) {
		if visitState[slug] == done {
			return
		}
		if visitState[slug] == visiting {
			for index := len(stack) - 1; index >= 0; index-- {
				invalid[stack[index]] = struct{}{}
				if stack[index] == slug {
					break
				}
			}
			return
		}
		visitState[slug] = visiting
		stack = append(stack, slug)
		for _, prerequisite := range metadata[slug].Prerequisites {
			if _, exists := pages[prerequisite]; exists {
				visit(prerequisite)
			}
		}
		stack = stack[:len(stack)-1]
		visitState[slug] = done
	}
	for slug := range pages {
		visit(slug)
	}

	changed := true
	for changed {
		changed = false
		for slug := range pages {
			if _, alreadyInvalid := invalid[slug]; alreadyInvalid {
				continue
			}
			for _, prerequisite := range metadata[slug].Prerequisites {
				if _, dependencyInvalid := invalid[prerequisite]; dependencyInvalid {
					invalid[slug] = struct{}{}
					changed = true
					break
				}
			}
		}
	}
	return invalid
}

func interestAffinity(page *types.WikiPage, interests []string) float64 {
	if page == nil || len(interests) == 0 {
		return 0.55
	}
	pageText := normalizeMappingText(page.Title + " " + page.Summary + " " + strings.Join(page.Aliases, " "))
	best := 0.0
	for _, interest := range interests {
		score := mappingSimilarity(pageText, normalizeMappingText(interest))
		if score > best {
			best = score
		}
	}
	if best == 0 {
		return 0.45
	}
	return math.Max(0.45, math.Min(1, best))
}

func recommendationExplanation(item RankedRecommendation, page *types.WikiPage) string {
	parts := make([]string, 0, 4)
	if item.PrerequisiteCount == 0 {
		parts = append(parts, "无需额外先修节点")
	} else {
		parts = append(parts, fmt.Sprintf("%d 个先修节点已达到高置信掌握", item.PrerequisiteCount))
	}
	parts = append(parts, fmt.Sprintf("当前掌握缺口 %.0f%%", item.MasteryGap*100))
	if page != nil && len(page.InLinks)+len(page.OutLinks) > 0 {
		parts = append(parts, fmt.Sprintf("连接知识图中的 %d 条关系", len(page.InLinks)+len(page.OutLinks)))
	}
	if item.InterestAffinity >= 0.7 {
		parts = append(parts, "与你近期反复关注的主题相关")
	}
	return strings.Join(parts, "；") + "。"
}

func (s *Service) Feedback(
	ctx context.Context, knowledgeBaseID, recommendationID, action string,
) (*types.LearningRecommendationFeedbackResult, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	recommendation, err := s.repo.GetRecommendation(ctx, scope, kbID, strings.TrimSpace(recommendationID))
	if err != nil {
		return nil, err
	}
	if recommendation == nil {
		return nil, ErrLearningObjectNotFound
	}
	action = strings.TrimSpace(action)
	status := ""
	switch action {
	case feedbackMastered:
		status = types.LearningRecommendationStatusAccepted
	case feedbackLater:
		status = types.LearningRecommendationStatusLater
	case feedbackNotInterested:
		status = types.LearningRecommendationStatusNotInterested
	case feedbackStart:
		status = types.LearningRecommendationStatusAccepted
	default:
		return nil, ErrInvalidFeedback
	}
	updated, err := s.repo.UpdateRecommendationFeedback(
		ctx, scope, kbID, recommendation.ID, status,
		jsonValue(map[string]any{"action": action}), s.now(),
	)
	if err != nil {
		return nil, err
	}
	if action == feedbackMastered {
		_, err = s.recordEvidence(ctx, recordEvidenceRequest{
			KnowledgeBaseID:    kbID,
			ExpectedGeneration: recommendation.ProfileGeneration,
			Mapping:            MappingInput{NodeSlug: recommendation.NodeSlug},
			EvidenceType:       types.LearningEvidenceTypeSelfAssessment,
			Direction:          DirectionPositive,
			Weight:             0.25,
			HalfLifeDays:       30,
			OccurredAt:         s.now(),
			IdempotencyKey:     "recommendation-self-report:" + recommendation.ID,
			Details:            jsonValue(map[string]any{"recommendation_id": recommendation.ID, "action": action}),
		})
		if err != nil && !errors.Is(err, interfaces.ErrLearningEvidenceTombstoned) {
			return nil, err
		}
	}
	profile, err := s.repo.EnsureProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	return &types.LearningRecommendationFeedbackResult{
		Recommendation: updated,
		StateRevision:  profile.StateRevision,
	}, nil
}

func (s *Service) StartSession(
	ctx context.Context, knowledgeBaseID, nodeSlug string,
) (*types.LearningSession, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	nodeSlug = strings.TrimSpace(nodeSlug)
	if nodeSlug == "" {
		return nil, ErrInvalidEvidence
	}
	page, err := s.wiki.GetPageBySlug(ctx, kbID, nodeSlug)
	if err != nil {
		return nil, err
	}
	if !learningPage(page) {
		return nil, ErrLearningObjectNotFound
	}
	profile, err := s.repo.EnsureProfile(ctx, scope, kbID)
	if err != nil {
		return nil, err
	}
	quiz, err := quizForPage(page)
	if err != nil {
		return nil, err
	}
	metadata := parsePageLearningMetadata(page)
	if metadata.Invalid {
		return nil, ErrInvalidEvidence
	}
	keyPoints := DeriveKeyPoints(metadata.KeyPoints, page.Summary, page.Title, 5)
	material := strings.TrimSpace(page.Summary)
	if material == "" {
		material = strings.TrimSpace(page.Content)
	}
	material = truncateRunes(material, maxMaterialRunes)
	session := &types.LearningSession{
		ID:                uuid.NewString(),
		KnowledgeBaseID:   kbID,
		NodeSlug:          nodeSlug,
		SourceMaterial:    material,
		KeyPoints:         types.StringArray(keyPoints),
		Status:            types.LearningSessionStatusActive,
		ProfileGeneration: profile.Generation,
	}
	if quiz != nil {
		session.Assessment = jsonValue(quiz)
	}
	if err = s.repo.CreateSession(ctx, scope, kbID, session); err != nil {
		return nil, err
	}
	return session, nil
}

func (s *Service) CompleteSession(
	ctx context.Context, knowledgeBaseID, sessionID, explanation string,
) (*types.LearningSessionResult, error) {
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	kbID := strings.TrimSpace(knowledgeBaseID)
	session, err := s.repo.GetSession(ctx, scope, kbID, strings.TrimSpace(sessionID))
	if err != nil {
		return nil, err
	}
	if session == nil {
		return nil, ErrLearningObjectNotFound
	}
	if session.Status != types.LearningSessionStatusActive {
		return nil, ErrSessionAlreadyClosed
	}
	page, pageErr := s.wiki.GetPageBySlug(ctx, kbID, session.NodeSlug)
	if pageErr != nil {
		return nil, pageErr
	}
	if !learningPage(page) {
		return nil, ErrLearningObjectNotFound
	}
	if len(session.Assessment) > 0 {
		return s.completeQuiz(ctx, kbID, session, explanation)
	}
	explanation = strings.TrimSpace(truncateRunes(explanation, maxExplanationRunes))
	if utf8.RuneCountInString(explanation) < 8 {
		return nil, ErrInvalidEvidence
	}
	rubric := ScoreExplanation(explanation, []string(session.KeyPoints))
	direction := DirectionNegative
	weight := 0.5 + 0.8*(1-rubric.Coverage)
	if rubric.Coverage >= 0.6 {
		direction = DirectionPositive
		weight = 0.6 + 0.6*rubric.Coverage
	}
	fingerprint := evidenceFingerprint(kbID, types.LearningEvidenceTypeExplanation, session.NodeSlug, "", "learning-session:"+session.ID)
	row := &types.LearningEvidence{
		KnowledgeBaseID: kbID, NodeSlug: session.NodeSlug, ProfileGeneration: session.ProfileGeneration,
		EvidenceType: types.LearningEvidenceTypeExplanation, Direction: direction, Weight: weight,
		HalfLifeDays: 120, OccurredAt: s.now(), Fingerprint: fingerprint,
		MappingMethod: MappingDirectNode, MappingScore: 1, MappingVersion: MappingVersion,
		Details: jsonValue(map[string]any{"session_id": session.ID, "rubric": rubric}),
	}
	completed, err := s.repo.CommitSessionEvidence(ctx, scope, kbID, session.ID, explanation,
		session.ProfileGeneration, jsonValue(rubric), []*types.LearningEvidence{row})
	if err != nil {
		return nil, err
	}
	state, err := s.recomputeNode(ctx, scope, kbID, session.NodeSlug)
	if err != nil {
		return nil, err
	}
	rows, err := s.repo.ListNodeEvidence(ctx, scope, kbID, session.NodeSlug)
	if err != nil {
		return nil, err
	}
	var stored *types.LearningEvidence
	for _, candidate := range rows {
		if candidate.Fingerprint == fingerprint {
			stored = candidate
			break
		}
	}
	for _, recommendation := range mustRecommendations(s.repo.ListAllRecommendations(ctx, scope, kbID)) {
		if recommendation != nil && recommendation.NodeSlug == session.NodeSlug &&
			recommendation.Status != types.LearningRecommendationStatusCompleted {
			_, _ = s.repo.UpdateRecommendationFeedback(
				ctx, scope, kbID, recommendation.ID,
				types.LearningRecommendationStatusCompleted,
				jsonValue(map[string]any{"action": "session_completed", "session_id": session.ID}),
				s.now(),
			)
		}
	}
	return &types.LearningSessionResult{
		Session:  completed,
		Evidence: stored,
		State:    state,
	}, nil
}

func mustRecommendations(items []*types.LearningRecommendation, err error) []*types.LearningRecommendation {
	if err != nil {
		return nil
	}
	return items
}

func truncateRunes(value string, limit int) string {
	if limit <= 0 || utf8.RuneCountInString(value) <= limit {
		return value
	}
	return string([]rune(value)[:limit])
}

// Stable ordering makes metadata-derived prerequisite and key-point output
// deterministic in benchmark snapshots.
func sortedStrings(values []string) []string {
	copyOf := append([]string(nil), values...)
	sort.Strings(copyOf)
	return copyOf
}

// InvalidPrerequisiteCandidates exposes the same graph validity policy used by
// the service to offline studies, before either ranking method sees the pool.
func InvalidPrerequisiteCandidates(candidates []RecommendationCandidate) map[string]struct{} {
	pages := make(map[string]*types.WikiPage)
	metadata := make(map[string]pageLearningMetadata)
	for _, c := range candidates {
		pages[c.NodeSlug] = &types.WikiPage{Slug: c.NodeSlug, Status: types.WikiPageStatusPublished}
		metadata[c.NodeSlug] = pageLearningMetadata{Prerequisites: c.Prerequisites}
	}
	return invalidPrerequisiteNodes(pages, metadata)
}
