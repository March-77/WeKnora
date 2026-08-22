package evalcmd

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadWikiCacheABRequestIsStrict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "request.json")
	data := `{"model_id":"m","system_rules":"rules","shared_context":"shared","repetitions":2,"temperature":0,"seed":2026,"cases":[{"case_key":"a","legacy_rendered_prompt":"legacy-a","page_local":"page-a"},{"case_key":"b","legacy_rendered_prompt":"legacy-b","page_local":"page-b"}]}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	request, err := loadWikiCacheABRequest(path)
	if err != nil {
		t.Fatal(err)
	}
	if request.ModelID != "m" || len(request.Cases) != 2 {
		t.Fatalf("request=%+v", request)
	}

	if err := os.WriteFile(path, []byte(data[:len(data)-1]+`,"unknown":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadWikiCacheABRequest(path); err == nil {
		t.Fatal("unknown field should be rejected")
	}
}
