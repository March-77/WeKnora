// Command learning-graph-study evaluates held-out annotations with production
// algorithms. It never invokes a model or generates labels/predictions with one.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"time"

	l "github.com/Tencent/WeKnora/internal/application/service/learning"
)

type dataset struct {
	Status      string      `json:"status"`
	Source      string      `json:"source"`
	License     string      `json:"license"`
	Split       string      `json:"split"`
	Annotators  []string    `json:"annotators"`
	Protocol    string      `json:"protocol"`
	LabelOrigin string      `json:"label_origin"`
	Cases       []studyCase `json:"cases"`
}
type studyCase struct {
	ID           string                       `json:"id"`
	Group        string                       `json:"group"` // learner/course split unit, never a real identity
	Kind         string                       `json:"kind"`
	Stratum      string                       `json:"stratum"`
	Adjudicated  bool                         `json:"adjudicated"`
	Input        l.MappingInput               `json:"mapping_input"`
	Nodes        []l.MappingCandidate         `json:"mapping_nodes"`
	Label        *string                      `json:"mapping_label"` // empty means reject
	AsOf         time.Time                    `json:"as_of"`
	Evidence     []l.EvidencePoint            `json:"evidence"`
	Outcome      *float64                     `json:"outcome"`
	OutcomeAt    time.Time                    `json:"outcome_at"`
	ReadCount    int                          `json:"read_count"`
	Candidates   []l.RecommendationCandidate  `json:"candidates"`
	Histories    map[string][]l.EvidencePoint `json:"histories"`
	Excluded     []string                     `json:"excluded"`
	Relevant     []string                     `json:"relevant"`
	Reference    string                       `json:"reference"`
	HistoryItems []string                     `json:"history_items"`
	OutcomeItem  string                       `json:"outcome_item"`
	BaseRate     *float64                     `json:"base_rate"`
	Popularity   map[string]int               `json:"popularity"`
}
type observation struct {
	ID         string             `json:"id"`
	Group      string             `json:"group"`
	Kind       string             `json:"kind"`
	Stratum    string             `json:"stratum"`
	Method     string             `json:"method"`
	Metrics    map[string]float64 `json:"metrics"`
	Prediction any                `json:"prediction"`
}

func validate(d dataset, allowRegression bool) error {
	if d.Status != "human_adjudicated" && d.Status != "public_observed" && !(allowRegression && d.Status == "synthetic_regression") {
		return fmt.Errorf("dataset must be human_adjudicated; templates cannot establish effectiveness")
	}
	if (d.Split != "test" && d.Split != "development") || d.Source == "" || d.License == "" || d.Protocol == "" || len(d.Cases) == 0 {
		return fmt.Errorf("frozen test split, source, license, protocol and cases are required")
	}
	if d.Status == "human_adjudicated" && (len(d.Annotators) < 2 || strings.Contains(d.Source+d.License+d.Protocol, "REPLACE")) {
		return fmt.Errorf("independent annotation and adjudication require two pseudonymous annotators")
	}
	ids := map[string]bool{}
	if d.Status == "public_observed" && (d.LabelOrigin == "" || len(d.Annotators) > 0) {
		return fmt.Errorf("public observations require source label provenance, not invented annotators")
	}
	kinds := map[string]int{}
	for _, c := range d.Cases {
		if c.ID == "" || ids[c.ID] || c.Group == "" || c.Stratum == "" || (d.Status != "public_observed" && !c.Adjudicated) {
			return fmt.Errorf("%s: missing identity/group/stratum/adjudication or duplicate id", c.ID)
		}
		ids[c.ID] = true
		if d.Status == "public_observed" {
			if c.Reference == "" || c.Adjudicated {
				return fmt.Errorf("%s: public source reference required; no local adjudication claimed", c.ID)
			}
			if c.Kind != "mapping" && c.OutcomeItem == "" {
				return fmt.Errorf("%s: outcome item identity required", c.ID)
			}
			seen := map[string]bool{}
			for _, id := range c.HistoryItems {
				if id == c.OutcomeItem || seen[id] {
					return fmt.Errorf("%s: repeated or leaked item", c.ID)
				}
				seen[id] = true
			}
		}
		kinds[c.Kind]++
		switch c.Kind {
		case "mapping":
			known := map[string]bool{}
			for _, n := range c.Nodes {
				if n.Slug == "" || known[n.Slug] {
					return fmt.Errorf("%s: invalid candidate", c.ID)
				}
				known[n.Slug] = true
			}
			if c.Label == nil || (*c.Label != "" && !known[*c.Label]) {
				return fmt.Errorf("%s: mapping label outside candidate set", c.ID)
			}
		case "mastery":
			if c.BaseRate != nil && (*c.BaseRate < 0 || *c.BaseRate > 1) {
				return fmt.Errorf("invalid training base rate")
			}
			if c.AsOf.IsZero() || !c.OutcomeAt.After(c.AsOf) || c.Outcome == nil || (*c.Outcome != 0 && *c.Outcome != 1) || c.ReadCount < 0 {
				return fmt.Errorf("%s: held-out binary outcome must occur after prediction cutoff", c.ID)
			}
			for _, e := range c.Evidence {
				if e.OccurredAt.IsZero() || e.OccurredAt.After(c.AsOf) || math.IsNaN(e.Weight) || math.IsInf(e.Weight, 0) || e.Weight <= 0 {
					return fmt.Errorf("%s: future or invalid evidence", c.ID)
				}
			}
		case "recommendation":
			if c.AsOf.IsZero() {
				return fmt.Errorf("%s: recommendation cutoff required", c.ID)
			}
			for _, history := range c.Histories {
				for _, e := range history {
					if e.OccurredAt.IsZero() || e.OccurredAt.After(c.AsOf) {
						return fmt.Errorf("%s: recommendation evidence leaks future", c.ID)
					}
				}
			}
			known := map[string]bool{}
			for _, n := range c.Candidates {
				if n.NodeSlug == "" || known[n.NodeSlug] {
					return fmt.Errorf("%s: duplicate recommendation candidate", c.ID)
				}
				known[n.NodeSlug] = true
			}
			if len(c.Relevant) == 0 {
				return fmt.Errorf("%s: independent relevance labels required", c.ID)
			}
			seen := map[string]bool{}
			for _, slug := range c.Relevant {
				if !known[slug] || seen[slug] {
					return fmt.Errorf("%s: invalid relevant slug", c.ID)
				}
				seen[slug] = true
			}
		default:
			return fmt.Errorf("%s: unsupported kind", c.ID)
		}
	}
	// A source may legitimately support only one evaluation chain. Missing
	// chains must remain absent instead of requiring fabricated filler labels.
	return nil
}

func evaluate(d dataset) []observation {
	rows := []observation{}
	add := func(c studyCase, method string, pred any, metrics map[string]float64) {
		rows = append(rows, observation{c.ID, c.Group, c.Kind, c.Stratum, method, metrics, pred})
	}
	for _, c := range d.Cases {
		switch c.Kind {
		case "mapping":
			actual := l.MapEvidence(c.Input, c.Nodes)
			baseline := ""
			hits := 0
			for _, n := range c.Nodes {
				if strings.EqualFold(strings.TrimSpace(c.Input.Text), strings.TrimSpace(n.Title)) {
					baseline = n.Slug
					hits++
				}
			}
			if hits != 1 {
				baseline = ""
			}
			for method, pred := range map[string]string{"production": actual.NodeSlug, "title_exact": baseline} {
				metrics := map[string]float64{"accepted": 0, "correct_accepted": 0, "mappable": 0, "rejected": 0, "correct": 0}
				if pred != "" {
					metrics["accepted"] = 1
				} else {
					metrics["rejected"] = 1
				}
				if *c.Label != "" {
					metrics["mappable"] = 1
				}
				if pred == *c.Label {
					metrics["correct"] = 1
					if pred != "" {
						metrics["correct_accepted"] = 1
					}
				}
				add(c, method, pred, metrics)
			}
		case "mastery":
			actual := l.CalculateMastery(c.Evidence, c.AsOf)
			// A deliberately simple, frozen read-count baseline, plus no-information prior.
			for method, pred := range map[string]float64{"production": actual.Mastery, "read_count": math.Min(.95, .5+.05*float64(c.ReadCount)), "prior": .5} {
				add(c, method, pred, map[string]float64{"brier": math.Pow(pred-*c.Outcome, 2), "prediction": pred, "outcome": *c.Outcome})
			}
			if c.BaseRate != nil {
				pred := *c.BaseRate
				add(c, "training_rate", pred, map[string]float64{"brier": math.Pow(pred-*c.Outcome, 2), "prediction": pred, "outcome": *c.Outcome})
				correct := 0.0
				for _, e := range c.Evidence {
					if e.Direction == l.DirectionPositive {
						correct++
					}
				}
				pred = (1 + correct) / (2 + float64(len(c.Evidence)))
				add(c, "empirical_beta", pred, map[string]float64{"brier": math.Pow(pred-*c.Outcome, 2), "prediction": pred, "outcome": *c.Outcome})
			}
		case "recommendation":
			excluded := map[string]struct{}{}
			for _, slug := range c.Excluded {
				excluded[slug] = struct{}{}
			}
			for slug := range l.InvalidPrerequisiteCandidates(c.Candidates) {
				excluded[slug] = struct{}{}
			}
			states := map[string]l.RecommendationState{}
			for slug, history := range c.Histories {
				state := l.CalculateMastery(history, c.AsOf)
				states[slug] = l.RecommendationState{Mastery: state.Mastery, Confidence: state.Confidence, Status: state.Status}
			}
			ranked := l.RankRecommendations(c.Candidates, states, excluded, 5)
			production := []string{}
			for _, n := range ranked {
				production = append(production, n.NodeSlug)
			}
			// Shared eligibility isolates ranking quality: both systems use the exact
			// same authorized/prerequisite-eligible pool; baseline sorts by degree.
			eligible := l.RankRecommendations(c.Candidates, states, excluded, len(c.Candidates))
			links := map[string]int{}
			for _, n := range c.Candidates {
				links[n.NodeSlug] = n.LinkCount
			}
			baseline := []string{}
			for _, n := range eligible {
				baseline = append(baseline, n.NodeSlug)
			}
			sort.Slice(baseline, func(i, j int) bool {
				if links[baseline[i]] == links[baseline[j]] {
					return baseline[i] < baseline[j]
				}
				return links[baseline[i]] > links[baseline[j]]
			})
			if len(baseline) > 5 {
				baseline = baseline[:5]
			}
			for method, pred := range map[string][]string{"production": production, "degree": baseline} {
				add(c, method, pred, rankingMetrics(pred, c.Relevant))
			}
			if c.Popularity != nil {
				popular := []string{}
				for _, n := range eligible {
					popular = append(popular, n.NodeSlug)
				}
				sort.Slice(popular, func(i, j int) bool {
					if c.Popularity[popular[i]] == c.Popularity[popular[j]] {
						return popular[i] < popular[j]
					}
					return c.Popularity[popular[i]] > c.Popularity[popular[j]]
				})
				if len(popular) > 5 {
					popular = popular[:5]
				}
				add(c, "training_popularity", popular, rankingMetrics(popular, c.Relevant))
			}
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].ID == rows[j].ID {
			return rows[i].Method < rows[j].Method
		}
		return rows[i].ID < rows[j].ID
	})
	return rows
}
func rankingMetrics(pred, relevant []string) map[string]float64 {
	labels := map[string]bool{}
	for _, s := range relevant {
		labels[s] = true
	}
	hits, dcg, rr := 0., 0., 0.
	for i, s := range pred {
		if labels[s] {
			hits++
			dcg += 1 / math.Log2(float64(i+2))
			if rr == 0 {
				rr = 1 / float64(i+1)
			}
		}
	}
	ideal := 0.
	for i := 0; i < len(labels) && i < 5; i++ {
		ideal += 1 / math.Log2(float64(i+2))
	}
	return map[string]float64{"precision_at_5": hits / 5, "recall_at_5": hits / float64(len(labels)), "ndcg_at_5": dcg / ideal, "mrr": rr}
}
func summarize(rows []observation) map[string]map[string]any {
	groups := map[string][]observation{}
	for _, r := range rows {
		groups[r.Kind+"/"+r.Method] = append(groups[r.Kind+"/"+r.Method], r)
		groups[r.Kind+"/"+r.Stratum+"/"+r.Method] = append(groups[r.Kind+"/"+r.Stratum+"/"+r.Method], r)
	}
	result := map[string]map[string]any{}
	for key, group := range groups {
		sums := map[string]float64{}
		for _, r := range group {
			for m, v := range r.Metrics {
				sums[m] += v
			}
		}
		entry := map[string]any{"n": len(group)}
		if group[0].Kind == "mapping" {
			for _, pair := range [][2]string{{"precision", "accepted"}, {"recall", "mappable"}} {
				if sums[pair[1]] == 0 {
					entry[pair[0]] = nil
				} else {
					entry[pair[0]] = sums["correct_accepted"] / sums[pair[1]]
				}
			}
			entry["rejection_rate"] = sums["rejected"] / float64(len(group))
			entry["accuracy"] = sums["correct"] / float64(len(group))
		} else {
			for m, v := range sums {
				entry[m] = v / float64(len(group))
			}
		}
		if group[0].Kind == "mastery" {
			bins := [10][3]float64{}
			for _, r := range group {
				p := r.Metrics["prediction"]
				i := int(p * 10)
				if i > 9 {
					i = 9
				}
				bins[i][0]++
				bins[i][1] += p
				bins[i][2] += r.Metrics["outcome"]
			}
			ece := 0.
			for _, b := range bins {
				ece += math.Abs(b[1]-b[2]) / float64(len(group))
			}
			entry["ece"] = ece
			entry["bins_count_prediction_sum_outcome_sum"] = bins
		}
		result[key] = entry
	}
	return result
}
func git(args ...string) string {
	out, err := exec.Command("git", args...).Output()
	if err != nil {
		return "unavailable"
	}
	return strings.TrimSpace(string(out))
}
func run() error {
	input := flag.String("input", "", "frozen adjudicated dataset JSON")
	output := flag.String("output", "", "new report path (existing files are never overwritten)")
	regression := flag.Bool("allow-regression", false, "allow synthetic pipeline checks; never effectiveness evidence")
	flag.Parse()
	if *input == "" || *output == "" {
		return fmt.Errorf("-input and -output are required")
	}
	payload, err := os.ReadFile(*input)
	if err != nil {
		return err
	}
	var d dataset
	decoder := json.NewDecoder(strings.NewReader(string(payload)))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&d); err != nil {
		return err
	}
	var trailing any
	if err = decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("dataset must contain exactly one JSON object")
	}
	if err = validate(d, *regression); err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	rows := evaluate(d)
	report := map[string]any{"status": "executed_offline", "evidence_class": d.Status, "claim_limit": "Offline association, held-out prediction and expert relevance; no causal learning gain or online acceptance claim", "dataset_sha256": hex.EncodeToString(digest[:]), "source": d.Source, "license": d.License, "protocol": d.Protocol, "split": d.Split, "algorithm": l.AlgorithmVersion, "mapping": l.MappingVersion, "go": runtime.Version(), "commit": git("rev-parse", "HEAD"), "dirty": git("status", "--porcelain") != "", "created_at": time.Now().UTC(), "summary": summarize(rows), "cases": rows}
	encoded, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(*output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(encoded, '\n'))
	return err
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
