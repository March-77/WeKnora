package main

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/evalops/wikiab"
)

func TestRenderRequestIsDeterministicAndUsesFrozenLegacy(t *testing.T) {
	first, err := renderRequest("model-a", 3)
	if err != nil {
		t.Fatal(err)
	}
	second, err := renderRequest("model-a", 3)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(first, second) {
		t.Fatal("fixture rendering is not deterministic")
	}
	if len(first.Cases) != 3 || first.SharedContext == "" || first.SystemRules == "" {
		t.Fatalf("request=%+v", first)
	}
	for _, item := range first.Cases {
		if !strings.HasPrefix(item.LegacyRenderedPrompt, strings.SplitN(wikiab.LegacyWikiPageModifyPrompt, "{{", 2)[0]) {
			t.Fatalf("case %s is not rendered from frozen legacy template", item.CaseKey)
		}
		if strings.Contains(item.PageLocal, first.SharedContext) || !strings.HasPrefix(item.PageLocal, "\n<page_metadata>") {
			t.Fatalf("case %s did not isolate stable shared prefix", item.CaseKey)
		}
	}
}
