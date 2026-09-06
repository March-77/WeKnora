package evalcmd

import (
	"context"
	"fmt"
	"testing"

	sdk "github.com/Tencent/WeKnora/client"
)

type pagedRunService struct{ fakeRunService }

func (f *pagedRunService) ListEvaluationCases(_ context.Context, _ string, limit, offset int) (*sdk.EvaluationCaseList, error) {
	end := min(offset+limit, len(f.cases))
	return &sdk.EvaluationCaseList{Items: f.cases[offset:end], Total: len(f.cases)}, nil
}

func TestCollectEvaluationCasesBeyondServerPageLimit(t *testing.T) {
	fake := &pagedRunService{}
	for i := 0; i < 501; i++ {
		fake.cases = append(fake.cases, sdk.EvaluationCase{ID: fmt.Sprint(i)})
	}
	cases, err := collectEvaluationCases(context.Background(), fake, "run", 501)
	if err != nil || len(cases) != 501 {
		t.Fatalf("cases=%d err=%v", len(cases), err)
	}
	if _, err := collectEvaluationCases(context.Background(), fake, "run", 502); err == nil {
		t.Fatal("missing case accepted")
	}
}
