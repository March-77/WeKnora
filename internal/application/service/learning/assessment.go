package learning

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

// AuthoredQuiz is a versioned, source-backed practice instrument. Its answer
// key is persisted in the session snapshot, never accepted from a learner.
type AuthoredQuiz struct {
	Version   string         `json:"version"`
	Questions []QuizQuestion `json:"questions"`
}
type QuizQuestion struct {
	ID        string   `json:"id"`
	Prompt    string   `json:"prompt"`
	Options   []string `json:"options"`
	Answer    int      `json:"answer"`
	SourceRef string   `json:"source_ref"`
	Rationale string   `json:"rationale"`
}

func quizForPage(page *types.WikiPage) (*AuthoredQuiz, error) {
	root, err := page.PageMetadata.Map()
	if err != nil || root == nil {
		return nil, nil
	}
	metadata, ok := root["learning"].(map[string]any)
	if !ok {
		return nil, nil
	}
	raw, present := metadata["quiz"]
	if !present {
		return nil, nil
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return nil, ErrInvalidEvidence
	}
	var required struct {
		Questions []struct {
			Answer *int `json:"answer"`
		} `json:"questions"`
	}
	if json.Unmarshal(data, &required) != nil {
		return nil, ErrInvalidEvidence
	}
	for _, q := range required.Questions {
		if q.Answer == nil {
			return nil, ErrInvalidEvidence
		}
	}
	var quiz AuthoredQuiz
	if err = json.Unmarshal(data, &quiz); err != nil || strings.TrimSpace(quiz.Version) == "" || len(quiz.Questions) == 0 || len(quiz.Questions) > 20 {
		return nil, ErrInvalidEvidence
	}
	ids := map[string]bool{}
	for _, q := range quiz.Questions {
		if strings.TrimSpace(q.ID) == "" || ids[q.ID] || strings.TrimSpace(q.Prompt) == "" || len(q.Options) < 2 || len(q.Options) > 8 || q.Answer < 0 || q.Answer >= len(q.Options) || strings.TrimSpace(q.Rationale) == "" {
			return nil, ErrInvalidEvidence
		}
		ids[q.ID] = true
		sourceOK := false
		for _, ref := range page.SourceRefs {
			if q.SourceRef != "" && types.WikiSourceKnowledgeID(ref) == types.WikiSourceKnowledgeID(q.SourceRef) {
				sourceOK = true
			}
		}
		if !sourceOK {
			return nil, ErrInvalidEvidence
		}
		seen := map[string]bool{}
		for _, option := range q.Options {
			option = strings.TrimSpace(option)
			if option == "" || seen[option] {
				return nil, ErrInvalidEvidence
			}
			seen[option] = true
		}
	}
	return &quiz, nil
}

// PublicQuiz excludes answers and rationales until completion. An authorized
// Wiki editor can see authored metadata: this is formative practice, not an exam.
func PublicQuiz(session *types.LearningSession) any {
	if session == nil || len(session.Assessment) == 0 {
		return nil
	}
	var quiz AuthoredQuiz
	if json.Unmarshal(session.Assessment, &quiz) != nil {
		return nil
	}
	questions := make([]map[string]any, 0, len(quiz.Questions))
	for _, q := range quiz.Questions {
		row := map[string]any{"id": q.ID, "prompt": q.Prompt, "options": q.Options, "source_ref": q.SourceRef}
		if session.Status == types.LearningSessionStatusCompleted {
			row["answer"] = q.Answer
			row["rationale"] = q.Rationale
		}
		questions = append(questions, row)
	}
	return map[string]any{"version": quiz.Version, "questions": questions}
}

func (s *Service) completeQuiz(ctx context.Context, kbID string, session *types.LearningSession, response string) (*types.LearningSessionResult, error) {
	var quiz AuthoredQuiz
	var rawAnswers map[string]*int
	if json.Unmarshal(session.Assessment, &quiz) != nil || json.Unmarshal([]byte(response), &rawAnswers) != nil || len(rawAnswers) != len(quiz.Questions) || len(quiz.Questions) == 0 || len(quiz.Questions) > 20 {
		return nil, ErrInvalidEvidence
	}
	answers := map[string]int{}
	page, err := s.wiki.GetPageBySlug(ctx, kbID, session.NodeSlug)
	if err != nil {
		return nil, err
	}
	for _, q := range quiz.Questions {
		if !evidenceSourceCurrent(&types.LearningEvidence{SourceRef: q.SourceRef}, page) {
			return nil, ErrLearningObjectNotFound
		}
	}
	for key, value := range rawAnswers {
		if value == nil {
			return nil, ErrInvalidEvidence
		}
		answers[key] = *value
	}
	for _, q := range quiz.Questions {
		answer, ok := answers[q.ID]
		if !ok || answer < 0 || answer >= len(q.Options) {
			return nil, ErrInvalidEvidence
		}
	}
	scope, err := ResolveScope(ctx)
	if err != nil {
		return nil, err
	}
	rubric := RubricResult{Version: "authored-quiz/v1"}
	rows := make([]*types.LearningEvidence, 0, len(quiz.Questions))
	for _, q := range quiz.Questions {
		direction := DirectionNegative
		if answers[q.ID] == q.Answer {
			direction = DirectionPositive
			rubric.MatchedKeyPoints = append(rubric.MatchedKeyPoints, q.Prompt)
		} else {
			rubric.MissingKeyPoints = append(rubric.MissingKeyPoints, q.Prompt)
		}
		// One first-attempt evidence per immutable question version. Reopening or
		// copying a revealed answer cannot increase confidence or erase a failure.
		key := "quiz:" + evidenceFingerprint(session.NodeSlug, quiz.Version, q.ID)
		rows = append(rows, &types.LearningEvidence{
			KnowledgeBaseID: kbID, NodeSlug: session.NodeSlug, ProfileGeneration: session.ProfileGeneration,
			EvidenceType: types.LearningEvidenceTypeQuizAnswer, Direction: direction, Weight: 1.2, HalfLifeDays: 120, OccurredAt: s.now(),
			SourceRef: q.SourceRef, Fingerprint: evidenceFingerprint(kbID, types.LearningEvidenceTypeQuizAnswer, "", q.SourceRef, key),
			MappingMethod: MappingDirectNode, MappingScore: 1, MappingVersion: MappingVersion,
			Details: jsonValue(map[string]any{"session_id": session.ID, "quiz_version": quiz.Version, "question_id": q.ID, "selected": answers[q.ID], "answer": q.Answer, "rationale": q.Rationale, "first_attempt_only": true}),
		})
	}
	rubric.Coverage = float64(len(rubric.MatchedKeyPoints)) / float64(len(quiz.Questions))
	completed, err := s.repo.CommitSessionEvidence(ctx, scope, kbID, session.ID, response, session.ProfileGeneration, jsonValue(rubric), rows)
	if err != nil {
		return nil, err
	}
	state, err := s.recomputeNode(ctx, scope, kbID, session.NodeSlug)
	if err != nil {
		return nil, err
	}
	return &types.LearningSessionResult{Session: completed, State: state}, nil
}
