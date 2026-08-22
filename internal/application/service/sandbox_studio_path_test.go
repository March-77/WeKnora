package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/sandbox"
)

func TestResolveSandboxStudioPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		raw       string
		allowRoot bool
		want      string
		wantErr   error
	}{
		{name: "relative", raw: "slides/deck.pptx", want: "/workspace/output/slides/deck.pptx"},
		{name: "api absolute", raw: "/workspace/output/data.xlsx", want: "/workspace/output/data.xlsx"},
		{name: "encoded unicode", raw: "%E6%8A%A5%E5%91%8A%2F%E6%BC%94%E7%A4%BA.pptx", want: "/workspace/output/报告/演示.pptx"},
		{name: "root", raw: ".", allowRoot: true, want: sandbox.SessionOutputRoot},
		{name: "empty root", raw: "", allowRoot: true, want: sandbox.SessionOutputRoot},
		{name: "root object refused", raw: "/workspace/output", wantErr: ErrSandboxStudioInvalidPath},
		{name: "absolute escape", raw: "/workspace/output-evil/x", wantErr: ErrSandboxStudioPathEscape},
		{name: "plain traversal", raw: "../secret", wantErr: ErrSandboxStudioPathEscape},
		{name: "encoded traversal", raw: "%2e%2e%2fsecret", wantErr: ErrSandboxStudioPathEscape},
		{name: "double encoded traversal", raw: "%252e%252e%252fsecret", wantErr: ErrSandboxStudioPathEscape},
		{name: "encoded absolute", raw: "%2fetc%2fpasswd", wantErr: ErrSandboxStudioPathEscape},
		{name: "nul", raw: "ok%00bad", wantErr: ErrSandboxStudioInvalidPath},
		{name: "backslash", raw: `..\\secret`, wantErr: ErrSandboxStudioInvalidPath},
		{name: "bad percent", raw: "%zz", wantErr: ErrSandboxStudioInvalidPath},
		{name: "too long", raw: strings.Repeat("a", SandboxStudioMaxPathBytes+1), wantErr: ErrSandboxStudioInvalidPath},
		{name: "over encoded", raw: strings.Repeat("%25", sandboxStudioMaxDecodes+1) + "2e", wantErr: ErrSandboxStudioInvalidPath},
	}
	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolveSandboxStudioPath(tt.raw, tt.allowRoot)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("error = %v, want errors.Is(%v)", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("path = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSandboxStudioPathWithinRootUsesSeparatorBoundary(t *testing.T) {
	t.Parallel()
	if !sandboxStudioPathWithinRoot("/workspace/output/a") {
		t.Fatal("expected child to be contained")
	}
	if sandboxStudioPathWithinRoot("/workspace/output-evil/a") {
		t.Fatal("same-prefix sibling must not be contained")
	}
}
