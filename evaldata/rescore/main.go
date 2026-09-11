// Offline rescoring of exported real outputs. No providers, database writes,
// baseline promotion, or replacement of original evidence.
package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Tencent/WeKnora/internal/evalops"
	"github.com/Tencent/WeKnora/internal/types"
)

func main() {
	input := flag.String("input", "", "existing suite output directory")
	output := flag.String("output", "", "new JSONL path")
	flag.Parse()
	if err := run(*input, *output); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(input, output string) error {
	paths, err := filepath.Glob(filepath.Join(input, "*", "evidence", "case-details.jsonl"))
	if err != nil || len(paths) == 0 {
		return fmt.Errorf("no exported case details")
	}
	out, err := os.OpenFile(output, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer out.Close()
	enc := json.NewEncoder(out)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		hash := sha256.Sum256(data)
		scanner := bufio.NewScanner(strings.NewReader(string(data)))
		scanner.Buffer(make([]byte, 65536), 32<<20)
		for scanner.Scan() {
			var detail types.EvaluationCaseDetail
			if err := json.Unmarshal(scanner.Bytes(), &detail); err != nil {
				return err
			}
			c := detail.Case
			var meta struct {
				Language string   `json:"language"`
				Task     string   `json:"task"`
				Answers  []string `json:"answers"`
				Groups   []any    `json:"answer_groups"`
				Refusal  bool     `json:"expected_refusal"`
			}
			if err := json.Unmarshal(c.InputSnapshot, &meta); err != nil {
				return err
			}
			body := evalops.AnswerBody(c.GeneratedAnswer)
			scores := map[string]float64{}
			if meta.Task != "retrieval" {
				if len(meta.Answers) == 0 && c.ExpectedAnswer != "" {
					meta.Answers = []string{c.ExpectedAnswer}
				}
				scores["answer_em"], scores["answer_f1"] = evalops.AnswerScores(body, meta.Answers, meta.Language)
				if meta.Task == "robustness" {
					score := evalops.RGBAnswerCorrectV2(body, meta.Groups, meta.Language)
					if meta.Refusal {
						score = 0
						p := strings.ToLower(body)
						if strings.Contains(p, "信息不足") || strings.Contains(p, "insufficient information") {
							score = 1
						}
					}
					scores["rgb_answer_accuracy"] = score
				}
			}
			row := map[string]any{"dataset": filepath.Base(filepath.Dir(filepath.Dir(path))), "run_id": c.RunID, "case_key": c.CaseKey, "language": meta.Language, "answer_body": body, "v2_scores": scores, "original_metrics": detail.Metrics, "source_sha256": hex.EncodeToString(hash[:]), "answer_scoring_version": "v2", "operation": "offline_rescore", "provider_requests": 0, "formal_baseline": false}
			if err := enc.Encode(row); err != nil {
				return err
			}
		}
		if err := scanner.Err(); err != nil {
			return err
		}
	}
	return out.Sync()
}
