// Command learning-graph-eval runs the deterministic Learning Graph offline
// regression suite. All bundled fixtures are explicitly synthetic; this
// command validates engineering behavior, not real-world learning effects.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	learning "github.com/Tencent/WeKnora/internal/application/service/learning"
	"github.com/Tencent/WeKnora/internal/types"
	jsonschema "github.com/santhosh-tekuri/jsonschema/v6"
)

const schemaVersion = 1

type mappingInput struct {
	KnowledgeBaseID string   `json:"knowledge_base_id"`
	SourceRef       *string  `json:"source_ref"`
	Title           string   `json:"title"`
	Aliases         []string `json:"aliases"`
	Text            string   `json:"text"`
}

type mappingCandidate struct {
	Slug         string   `json:"slug"`
	Title        string   `json:"title"`
	Aliases      []string `json:"aliases"`
	SourceRefs   []string `json:"source_refs"`
	LexicalScore float64  `json:"lexical_score"`
}

type mappingExpected struct {
	Decision string  `json:"decision"`
	Slug     *string `json:"slug"`
	Method   *string `json:"method"`
	Reason   *string `json:"reason"`
}

type mappingCase struct {
	SchemaVersion int                `json:"schema_version"`
	ID            string             `json:"id"`
	Synthetic     bool               `json:"synthetic"`
	Stratum       string             `json:"stratum"`
	Input         mappingInput       `json:"input"`
	Candidates    []mappingCandidate `json:"candidates"`
	Expected      mappingExpected    `json:"expected"`
	Notes         string             `json:"notes"`
}

type calibrationCase struct {
	SchemaVersion      int     `json:"schema_version"`
	ID                 string  `json:"id"`
	Synthetic          bool    `json:"synthetic"`
	Prediction         float64 `json:"prediction"`
	Outcome            float64 `json:"outcome"`
	BaselineReadCount  int     `json:"baseline_read_count"`
	BaselinePrediction float64 `json:"baseline_prediction"`
}

type goldenBin struct {
	Lower             float64 `json:"lower"`
	Upper             float64 `json:"upper"`
	Count             int     `json:"count"`
	MeanConfidence    float64 `json:"mean_confidence"`
	EmpiricalAccuracy float64 `json:"empirical_accuracy"`
}

type goldenMetric struct {
	BrierScore float64     `json:"brier_score"`
	ECE        float64     `json:"ece"`
	Bins       []goldenBin `json:"bins"`
}

type calibrationGolden struct {
	SchemaVersion     int          `json:"schema_version"`
	SampleCount       int          `json:"sample_count"`
	LearningModel     goldenMetric `json:"learning_model"`
	ReadCountBaseline goldenMetric `json:"read_count_baseline"`
	FloatTolerance    float64      `json:"float_tolerance"`
}

type evidenceFixture struct {
	SchemaVersion int `json:"schema_version"`
	Algorithm     struct {
		FloatTolerance float64 `json:"float_tolerance"`
	} `json:"algorithm"`
	Cases []evidenceCase `json:"cases"`
}

type evidenceCase struct {
	ID                string                 `json:"id"`
	AsOf              time.Time              `json:"as_of"`
	ProfileGeneration int64                  `json:"profile_generation"`
	Evidence          []evidenceRow          `json:"evidence"`
	Expected          map[string]interface{} `json:"expected"`
}

type evidenceRow struct {
	ID               string    `json:"id"`
	Type             string    `json:"type"`
	Direction        string    `json:"direction"`
	RawWeight        float64   `json:"raw_weight"`
	HalfLifeDays     float64   `json:"half_life_days"`
	OccurredAt       time.Time `json:"occurred_at"`
	Revoked          bool      `json:"revoked"`
	SourceGeneration int64     `json:"source_generation"`
}

type prerequisiteFixture struct {
	SchemaVersion int                `json:"schema_version"`
	Nodes         []prerequisiteNode `json:"nodes"`
	Expectations  struct {
		Eligible                []string          `json:"eligible"`
		Ineligible              map[string]string `json:"ineligible"`
		TopK                    int               `json:"top_k"`
		MinimumDistinctBranches int               `json:"minimum_distinct_branches"`
	} `json:"expectations"`
}

type prerequisiteNode struct {
	Slug          string   `json:"slug"`
	Branch        string   `json:"branch"`
	Prerequisites []string `json:"prerequisites"`
	Visible       bool     `json:"visible"`
	Archived      bool     `json:"archived"`
	Blocked       bool     `json:"blocked"`
	Mastery       float64  `json:"mastery"`
	Confidence    float64  `json:"confidence"`
	Components    struct {
		GraphImportance  float64 `json:"graph_importance"`
		InterestAffinity float64 `json:"interest_affinity"`
		DifficultyFit    float64 `json:"difficulty_fit"`
		Novelty          float64 `json:"novelty"`
	} `json:"components"`
}

type versions struct {
	Algorithm string `json:"algorithm"`
	Mapping   string `json:"mapping"`
	Rubric    string `json:"rubric"`
}

type environment struct {
	Go   string `json:"go"`
	OS   string `json:"os"`
	Arch string `json:"arch"`
}

type evaluationResult struct {
	SchemaVersion    int                      `json:"schema_version"`
	GeneratedAt      time.Time                `json:"generated_at"`
	CommitSHA        string                   `json:"commit_sha"`
	SyntheticFixture bool                     `json:"synthetic_fixture"`
	Versions         versions                 `json:"versions"`
	FixtureSHA256    map[string]string        `json:"fixture_sha256"`
	Command          string                   `json:"command"`
	Environment      environment              `json:"environment"`
	Metrics          map[string]interface{}   `json:"metrics"`
	Cases            []map[string]interface{} `json:"cases"`
}

type evaluator struct {
	fixtures string
	schemas  string
	check    bool
	failures []string
	cases    []map[string]interface{}
}

func main() {
	fixtureDir := flag.String("fixtures", "benchmarks/learning-graph/fixtures", "fixture directory")
	outputPath := flag.String("output", "", "write JSON result to this path instead of stdout")
	check := flag.Bool("check", false, "fail if any golden or quality gate is violated")
	flag.Parse()

	result, failures, err := run(*fixtureDir, *check)
	if err != nil {
		fmt.Fprintln(os.Stderr, "learning-graph-eval:", err)
		os.Exit(2)
	}
	payload, err := json.MarshalIndent(result, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "learning-graph-eval: encode result:", err)
		os.Exit(2)
	}
	payload = append(payload, '\n')
	if *outputPath == "" {
		_, err = os.Stdout.Write(payload)
	} else {
		err = os.WriteFile(*outputPath, payload, 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "learning-graph-eval: write result:", err)
		os.Exit(2)
	}
	if *check && len(failures) > 0 {
		for _, failure := range failures {
			fmt.Fprintln(os.Stderr, "FAIL:", failure)
		}
		os.Exit(1)
	}
}

func run(fixtureDir string, check bool) (evaluationResult, []string, error) {
	absFixtures, err := filepath.Abs(fixtureDir)
	if err != nil {
		return evaluationResult{}, nil, err
	}
	e := &evaluator{
		fixtures: absFixtures,
		schemas:  filepath.Join(filepath.Dir(absFixtures), "schemas"),
		check:    check,
	}

	mappingMetrics, mappingStrata, err := e.evaluateMapping()
	if err != nil {
		return evaluationResult{}, nil, err
	}
	calibrationMetrics, err := e.evaluateCalibration()
	if err != nil {
		return evaluationResult{}, nil, err
	}
	evidenceMetrics, err := e.evaluateEvidence()
	if err != nil {
		return evaluationResult{}, nil, err
	}
	recommendationMetrics, err := e.evaluatePrerequisites()
	if err != nil {
		return evaluationResult{}, nil, err
	}

	result := evaluationResult{
		SchemaVersion:    schemaVersion,
		GeneratedAt:      time.Now().UTC(),
		CommitSHA:        gitCommit(),
		SyntheticFixture: true,
		Versions: versions{
			Algorithm: learning.AlgorithmVersion,
			Mapping:   learning.MappingVersion,
			Rubric:    learning.RubricVersion,
		},
		FixtureSHA256: fixtureHashes(absFixtures),
		Command:       "go run ./cmd/learning-graph-eval -fixtures " + filepath.ToSlash(fixtureDir) + commandCheckSuffix(check),
		Environment:   environment{Go: runtime.Version(), OS: runtime.GOOS, Arch: runtime.GOARCH},
		Metrics: map[string]interface{}{
			"mapping":                    mappingMetrics,
			"mapping_by_stratum":         mappingStrata,
			"calibration":                calibrationMetrics,
			"evidence_sequences":         evidenceMetrics,
			"recommendation_constraints": recommendationMetrics,
			"failure_count":              len(e.failures),
		},
		Cases: e.cases,
	}
	if err := validateValue(filepath.Join(e.schemas, "evaluation-result.schema.json"), result); err != nil {
		return evaluationResult{}, nil, fmt.Errorf("result schema: %w", err)
	}
	return result, e.failures, nil
}

func (e *evaluator) evaluateMapping() (learning.MappingMetrics, map[string]learning.MappingMetrics, error) {
	path := filepath.Join(e.fixtures, "mapping-cases.jsonl")
	var rows []mappingCase
	if err := loadJSONL(path, filepath.Join(e.schemas, "mapping-case.schema.json"), &rows); err != nil {
		return learning.MappingMetrics{}, nil, err
	}
	if len(rows) < 100 {
		e.fail("mapping: expected at least 100 cases, got %d", len(rows))
	}
	seen := make(map[string]struct{}, len(rows))
	all := make([]learning.MappingEvaluationCase, 0, len(rows))
	byStratumCases := make(map[string][]learning.MappingEvaluationCase)
	for _, row := range rows {
		if _, duplicate := seen[row.ID]; duplicate {
			e.fail("mapping: duplicate id %s", row.ID)
		}
		seen[row.ID] = struct{}{}
		candidates := make([]learning.MappingCandidate, 0, len(row.Candidates))
		scored := make([]learning.MappingAlternative, 0, len(row.Candidates))
		for _, candidate := range row.Candidates {
			candidates = append(candidates, learning.MappingCandidate{
				Slug: candidate.Slug, Title: candidate.Title, Aliases: candidate.Aliases,
				SourceRefs: candidate.SourceRefs,
			})
			scored = append(scored, learning.MappingAlternative{NodeSlug: candidate.Slug, Score: candidate.LexicalScore})
		}
		var actual learning.MappingResult
		switch row.Stratum {
		case "source_ref_exact":
			sourceRef := ""
			if row.Input.SourceRef != nil {
				sourceRef = *row.Input.SourceRef
			}
			actual = learning.MapEvidence(learning.MappingInput{SourceRef: sourceRef}, candidates)
		case "title_alias_exact":
			actual = learning.MapEvidence(learning.MappingInput{Text: row.Input.Title}, candidates)
		default:
			actual = learning.SelectScoredMapping(scored)
		}
		mappable := row.Expected.Decision == "map"
		accepted := !actual.Rejected
		correct := false
		if mappable && accepted && row.Expected.Slug != nil && actual.NodeSlug == *row.Expected.Slug {
			correct = actual.Method == expectedMappingMethod(row.Stratum)
		}
		caseMetric := learning.MappingEvaluationCase{Mappable: mappable, Accepted: accepted, Correct: correct}
		all = append(all, caseMetric)
		byStratumCases[row.Stratum] = append(byStratumCases[row.Stratum], caseMetric)
		passed := (mappable && correct) || (!mappable && actual.Rejected)
		if !passed {
			e.fail("mapping %s: expected %s/%v, got method=%s slug=%s rejected=%t", row.ID, row.Expected.Decision, row.Expected.Slug, actual.Method, actual.NodeSlug, actual.Rejected)
		}
		e.cases = append(e.cases, map[string]interface{}{
			"kind": "mapping", "id": row.ID, "stratum": row.Stratum, "passed": passed,
			"actual_method": actual.Method, "actual_slug": nullableString(actual.NodeSlug), "score": actual.Score,
		})
	}
	metrics := learning.CalculateMappingMetrics(all)
	if metrics.Precision < 0.90 {
		e.fail("mapping precision %.4f is below 0.90", metrics.Precision)
	}
	strata := make(map[string]learning.MappingMetrics, len(byStratumCases))
	for name, cases := range byStratumCases {
		strata[name] = learning.CalculateMappingMetrics(cases)
	}
	return metrics, strata, nil
}

func (e *evaluator) evaluateCalibration() (map[string]interface{}, error) {
	var rows []calibrationCase
	if err := loadJSONL(
		filepath.Join(e.fixtures, "calibration-cases.jsonl"),
		filepath.Join(e.schemas, "calibration-case.schema.json"), &rows,
	); err != nil {
		return nil, err
	}
	var golden calibrationGolden
	if err := loadJSON(
		filepath.Join(e.fixtures, "calibration-expected.json"),
		filepath.Join(e.schemas, "calibration-expected.schema.json"), &golden,
	); err != nil {
		return nil, err
	}
	learningCases := make([]learning.CalibrationCase, 0, len(rows))
	baselineCases := make([]learning.CalibrationCase, 0, len(rows))
	for _, row := range rows {
		learningCases = append(learningCases, learning.CalibrationCase{Prediction: row.Prediction, Outcome: row.Outcome})
		baselineCases = append(baselineCases, learning.CalibrationCase{Prediction: row.BaselinePrediction, Outcome: row.Outcome})
	}
	model := learning.CalculateCalibration(learningCases, 10)
	baseline := learning.CalculateCalibration(baselineCases, 10)
	if len(rows) != golden.SampleCount {
		e.fail("calibration sample count: expected %d, got %d", golden.SampleCount, len(rows))
	}
	e.compareCalibration("learning_model", model, golden.LearningModel, golden.FloatTolerance)
	e.compareCalibration("read_count_baseline", baseline, golden.ReadCountBaseline, golden.FloatTolerance)
	e.cases = append(e.cases, map[string]interface{}{
		"kind": "calibration", "id": "calibration-golden", "passed": calibrationMatches(model, golden.LearningModel, golden.FloatTolerance) && calibrationMatches(baseline, golden.ReadCountBaseline, golden.FloatTolerance),
	})
	return map[string]interface{}{
		"synthetic_only":      true,
		"learning_model":      model,
		"read_count_baseline": baseline,
	}, nil
}

func (e *evaluator) compareCalibration(label string, actual learning.CalibrationMetrics, expected goldenMetric, tolerance float64) {
	if !calibrationMatches(actual, expected, tolerance) {
		e.fail("calibration %s differs from golden", label)
	}
}

func calibrationMatches(actual learning.CalibrationMetrics, expected goldenMetric, tolerance float64) bool {
	if !closeFloat(actual.BrierScore, expected.BrierScore, tolerance) || !closeFloat(actual.ECE, expected.ECE, tolerance) || len(actual.Bins) != len(expected.Bins) {
		return false
	}
	for index := range actual.Bins {
		got, want := actual.Bins[index], expected.Bins[index]
		if got.Count != want.Count || !closeFloat(got.LowerBound, want.Lower, tolerance) || !closeFloat(got.UpperBound, want.Upper, tolerance) || !closeFloat(got.MeanPrediction, want.MeanConfidence, tolerance) || !closeFloat(got.ObservedAccuracy, want.EmpiricalAccuracy, tolerance) {
			return false
		}
	}
	return true
}

func (e *evaluator) evaluateEvidence() (map[string]interface{}, error) {
	var fixture evidenceFixture
	if err := loadJSON(
		filepath.Join(e.fixtures, "evidence-sequences.json"),
		filepath.Join(e.schemas, "evidence-sequences.schema.json"), &fixture,
	); err != nil {
		return nil, err
	}
	tolerance := fixture.Algorithm.FloatTolerance
	if tolerance <= 0 {
		tolerance = 1e-6
	}
	snapshots := make(map[string]learning.MasterySnapshot, len(fixture.Cases))
	acceptedByCase := make(map[string]int, len(fixture.Cases))
	casePass := make(map[string]bool, len(fixture.Cases))
	for _, row := range fixture.Cases {
		points := make([]learning.EvidencePoint, 0, len(row.Evidence))
		for _, item := range row.Evidence {
			if item.Revoked || (row.ProfileGeneration != 0 && item.SourceGeneration != 0 && item.SourceGeneration != row.ProfileGeneration) {
				continue
			}
			points = append(points, learning.EvidencePoint{
				EvidenceType: fixtureEvidenceType(item.Type), Direction: item.Direction,
				Weight: item.RawWeight, HalfLifeDays: item.HalfLifeDays, OccurredAt: item.OccurredAt,
			})
		}
		snapshot := learning.CalculateMastery(points, row.AsOf)
		snapshots[row.ID] = snapshot
		acceptedByCase[row.ID] = len(points)
		passed := compareEvidenceExpected(row.Expected, snapshot, len(points), tolerance)
		casePass[row.ID] = passed
		if !passed {
			e.fail("evidence %s differs from expected snapshot", row.ID)
		}
	}
	for _, row := range fixture.Cases {
		if other, ok := stringExpected(row.Expected, "equal_to_case"); ok {
			passed := sameSnapshot(snapshots[row.ID], snapshots[other], tolerance)
			casePass[row.ID] = casePass[row.ID] && passed
			if !passed {
				e.fail("evidence %s is not equal to %s", row.ID, other)
			}
		}
		e.cases = append(e.cases, map[string]interface{}{
			"kind": "evidence", "id": row.ID, "passed": casePass[row.ID],
			"accepted_evidence": acceptedByCase[row.ID], "snapshot": snapshots[row.ID],
		})
	}
	return map[string]interface{}{"count": len(fixture.Cases), "all_passed": allTrue(casePass)}, nil
}

func (e *evaluator) evaluatePrerequisites() (map[string]interface{}, error) {
	var fixture prerequisiteFixture
	if err := loadJSON(
		filepath.Join(e.fixtures, "prerequisite-graph.json"),
		filepath.Join(e.schemas, "prerequisite-graph.schema.json"), &fixture,
	); err != nil {
		return nil, err
	}
	states := make(map[string]learning.RecommendationState, len(fixture.Nodes))
	excluded := make(map[string]struct{})
	candidates := make([]learning.RecommendationCandidate, 0, len(fixture.Nodes))
	for _, node := range fixture.Nodes {
		status := learning.StatusLearning
		if node.Mastery >= 0.75 && node.Confidence >= 0.45 {
			status = learning.StatusMastered
		}
		states[node.Slug] = learning.RecommendationState{Mastery: node.Mastery, Confidence: node.Confidence, Status: status}
		if node.Blocked {
			excluded[node.Slug] = struct{}{}
		}
		if !node.Visible || node.Archived {
			continue
		}
		candidates = append(candidates, learning.RecommendationCandidate{
			NodeSlug: node.Slug, Title: node.Slug, Branch: node.Branch,
			Prerequisites: node.Prerequisites,
			LinkCount:     int(math.Round(node.Components.GraphImportance * 100)),
			Difficulty:    3, Interest: node.Components.InterestAffinity, Novelty: node.Components.Novelty,
		})
	}
	allRanked := learning.RankRecommendations(candidates, states, excluded, len(candidates))
	actualEligible := make([]string, 0, len(allRanked))
	for _, item := range allRanked {
		actualEligible = append(actualEligible, item.NodeSlug)
	}
	sort.Strings(actualEligible)
	expectedEligible := append([]string(nil), fixture.Expectations.Eligible...)
	sort.Strings(expectedEligible)
	eligibleMatch := strings.Join(actualEligible, "\x00") == strings.Join(expectedEligible, "\x00")
	if !eligibleMatch {
		e.fail("recommendation eligible set: expected %v, got %v", expectedEligible, actualEligible)
	}
	top := learning.RankRecommendations(candidates, states, excluded, fixture.Expectations.TopK)
	branchSet := make(map[string]struct{})
	nodeBySlug := make(map[string]prerequisiteNode, len(fixture.Nodes))
	for _, node := range fixture.Nodes {
		nodeBySlug[node.Slug] = node
	}
	violations := map[string]int{"prerequisite": 0, "permission": 0, "archived_or_blocked": 0, "cycle": 0}
	cycleNodes := prerequisiteCycles(fixture.Nodes)
	for _, item := range top {
		node := nodeBySlug[item.NodeSlug]
		branchSet[node.Branch] = struct{}{}
		if !node.Visible {
			violations["permission"]++
		}
		if node.Archived || node.Blocked {
			violations["archived_or_blocked"]++
		}
		if _, cyclic := cycleNodes[node.Slug]; cyclic {
			violations["cycle"]++
		}
		for _, prerequisite := range node.Prerequisites {
			state, ok := states[prerequisite]
			if !ok || state.Status != learning.StatusMastered {
				violations["prerequisite"]++
			}
		}
	}
	passed := eligibleMatch && len(branchSet) >= fixture.Expectations.MinimumDistinctBranches
	for label, count := range violations {
		if count != 0 {
			passed = false
			e.fail("recommendation %s violations: %d", label, count)
		}
	}
	if len(branchSet) < fixture.Expectations.MinimumDistinctBranches {
		e.fail("recommendation MMR branches: expected at least %d, got %d", fixture.Expectations.MinimumDistinctBranches, len(branchSet))
	}
	e.cases = append(e.cases, map[string]interface{}{
		"kind": "recommendation", "id": "prerequisite-graph", "passed": passed,
		"eligible": actualEligible, "top_k": recommendationSlugs(top), "distinct_branches": len(branchSet), "violations": violations,
	})
	return map[string]interface{}{
		"eligible": actualEligible, "top_k": recommendationSlugs(top), "distinct_branches": len(branchSet), "hard_violation_counts": violations,
	}, nil
}

func (e *evaluator) fail(format string, args ...interface{}) {
	e.failures = append(e.failures, fmt.Sprintf(format, args...))
}

func expectedMappingMethod(stratum string) string {
	switch stratum {
	case "source_ref_exact":
		return learning.MappingSourceRef
	case "title_alias_exact":
		return learning.MappingTitleExact
	default:
		return learning.MappingLexical
	}
}

func fixtureEvidenceType(value string) string {
	switch value {
	case "browse":
		return types.LearningEvidenceTypeDocumentView
	case "self_report_mastered":
		return types.LearningEvidenceTypeSelfAssessment
	case "quiz_correct", "quiz_incorrect":
		return types.LearningEvidenceTypeQuizAnswer
	case "citation_reuse":
		return types.LearningEvidenceTypeSourceUsed
	default:
		return value
	}
}

func compareEvidenceExpected(expected map[string]interface{}, snapshot learning.MasterySnapshot, accepted int, tolerance float64) bool {
	checks := map[string]float64{
		"alpha": snapshot.Alpha, "beta": snapshot.Beta, "mastery": snapshot.Mastery,
		"confidence": snapshot.Confidence, "effective_positive": snapshot.Alpha - 1,
	}
	for key, actual := range checks {
		if want, ok := numberExpected(expected, key); ok && !closeFloat(actual, want, tolerance) {
			return false
		}
	}
	if want, ok := numberExpected(expected, "accepted_evidence"); ok && int(want) != accepted {
		return false
	}
	if want, ok := stringExpected(expected, "status"); ok && snapshot.Status != want {
		return false
	}
	if forbidden, ok := stringExpected(expected, "must_not_status"); ok && snapshot.Status == forbidden {
		return false
	}
	return true
}

func numberExpected(values map[string]interface{}, key string) (float64, bool) {
	value, ok := values[key]
	if !ok {
		return 0, false
	}
	number, ok := value.(float64)
	return number, ok
}

func stringExpected(values map[string]interface{}, key string) (string, bool) {
	value, ok := values[key]
	if !ok {
		return "", false
	}
	text, ok := value.(string)
	return text, ok
}

func sameSnapshot(a, b learning.MasterySnapshot, tolerance float64) bool {
	return closeFloat(a.Alpha, b.Alpha, tolerance) && closeFloat(a.Beta, b.Beta, tolerance) &&
		closeFloat(a.Mastery, b.Mastery, tolerance) && closeFloat(a.Confidence, b.Confidence, tolerance) && a.Status == b.Status
}

func closeFloat(a, b, tolerance float64) bool {
	return !math.IsNaN(a) && !math.IsNaN(b) && math.Abs(a-b) <= tolerance
}

func allTrue(values map[string]bool) bool {
	for _, value := range values {
		if !value {
			return false
		}
	}
	return true
}

func prerequisiteCycles(nodes []prerequisiteNode) map[string]struct{} {
	graph := make(map[string][]string, len(nodes))
	for _, node := range nodes {
		graph[node.Slug] = append([]string(nil), node.Prerequisites...)
	}
	const (
		unseen = iota
		visiting
		done
	)
	state := make(map[string]int, len(nodes))
	stack := make([]string, 0, len(nodes))
	cycles := make(map[string]struct{})
	var visit func(string)
	visit = func(node string) {
		if state[node] == done {
			return
		}
		if state[node] == visiting {
			for index := len(stack) - 1; index >= 0; index-- {
				cycles[stack[index]] = struct{}{}
				if stack[index] == node {
					break
				}
			}
			return
		}
		state[node] = visiting
		stack = append(stack, node)
		for _, next := range graph[node] {
			if _, exists := graph[next]; exists {
				visit(next)
			}
		}
		stack = stack[:len(stack)-1]
		state[node] = done
	}
	for node := range graph {
		visit(node)
	}
	return cycles
}

func recommendationSlugs(items []learning.RankedRecommendation) []string {
	result := make([]string, 0, len(items))
	for _, item := range items {
		result = append(result, item.NodeSlug)
	}
	return result
}

func nullableString(value string) interface{} {
	if value == "" {
		return nil
	}
	return value
}

func commandCheckSuffix(check bool) string {
	if check {
		return " -check"
	}
	return ""
}

func gitCommit() string {
	command := exec.Command("git", "rev-parse", "HEAD")
	output, err := command.Output()
	if err != nil {
		return strings.Repeat("0", 40)
	}
	sha := strings.TrimSpace(string(output))
	if len(sha) != 40 {
		return strings.Repeat("0", 40)
	}
	return sha
}

func fixtureHashes(directory string) map[string]string {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return map[string]string{}
	}
	result := make(map[string]string)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		path := filepath.Join(directory, entry.Name())
		payload, readErr := os.ReadFile(path)
		if readErr != nil {
			continue
		}
		sum := sha256.Sum256(payload)
		result[entry.Name()] = hex.EncodeToString(sum[:])
	}
	return result
}

func loadJSON(path, schemaPath string, target interface{}) error {
	payload, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var raw interface{}
	if err = json.Unmarshal(payload, &raw); err != nil {
		return err
	}
	if err = validateValue(schemaPath, raw); err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	return json.Unmarshal(payload, target)
}

func loadJSONL(path, schemaPath string, target interface{}) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	rows := make([]json.RawMessage, 0)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for line := 1; scanner.Scan(); line++ {
		payload := append([]byte(nil), scanner.Bytes()...)
		if len(strings.TrimSpace(string(payload))) == 0 {
			return fmt.Errorf("%s:%d: blank line", filepath.Base(path), line)
		}
		var raw interface{}
		if err = json.Unmarshal(payload, &raw); err != nil {
			return fmt.Errorf("%s:%d: %w", filepath.Base(path), line, err)
		}
		if err = validateValue(schemaPath, raw); err != nil {
			return fmt.Errorf("%s:%d: %w", filepath.Base(path), line, err)
		}
		rows = append(rows, payload)
	}
	if err = scanner.Err(); err != nil {
		return err
	}
	payload, err := json.Marshal(rows)
	if err != nil {
		return err
	}
	return json.Unmarshal(payload, target)
}

func validateValue(schemaPath string, value interface{}) error {
	payload, err := os.ReadFile(schemaPath)
	if err != nil {
		return err
	}
	var schemaDocument interface{}
	if err = json.Unmarshal(payload, &schemaDocument); err != nil {
		return err
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	if err = compiler.AddResource("schema.json", schemaDocument); err != nil {
		return err
	}
	schema, err := compiler.Compile("schema.json")
	if err != nil {
		return err
	}
	// The validator accepts JSON-native maps/slices, not arbitrary Go structs.
	// Normalize through JSON so result validation follows the exact wire shape.
	instanceJSON, err := json.Marshal(value)
	if err != nil {
		return err
	}
	var instance interface{}
	if err = json.Unmarshal(instanceJSON, &instance); err != nil {
		return err
	}
	if err = schema.Validate(instance); err != nil {
		return err
	}
	return nil
}
