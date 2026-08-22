package handler

import (
	"net/http"
	"strings"
	"testing"
)

func TestSandboxStudioFileHeadersNeverRenderAtApplicationOrigin(t *testing.T) {
	t.Parallel()
	header := make(http.Header)
	applySandboxStudioFileHeaders(header, "text/html; charset=utf-8", `probe\".html`)

	if disposition := header.Get("Content-Disposition"); !strings.HasPrefix(disposition, "attachment;") || strings.Contains(disposition, "\r") || strings.Contains(disposition, "\n") {
		t.Fatalf("unsafe content disposition: %q", disposition)
	}
	if header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Fatalf("CSP = %q", header.Get("Content-Security-Policy"))
	}
	if header.Get("X-Content-Type-Options") != "nosniff" ||
		header.Get("X-Frame-Options") != "DENY" ||
		header.Get("Cross-Origin-Resource-Policy") != "same-origin" ||
		header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("missing direct-navigation protections: %#v", header)
	}
}
