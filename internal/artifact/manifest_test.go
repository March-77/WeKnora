package artifact

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
)

func TestInspectRecognizesContentAuthenticatedPreviews(t *testing.T) {
	tests := []struct {
		name       string
		fileName   string
		data       []byte
		wantKind   string
		wantMIME   string
		wantRender string
	}{
		{
			name:       "pptx regardless of extension",
			fileName:   "renamed.bin",
			data:       makeOOXML(t, presentationContentType, "ppt/presentation.xml"),
			wantKind:   "presentation",
			wantMIME:   MIMEPresentation,
			wantRender: "pptx",
		},
		{
			name:       "xlsx",
			fileName:   "metrics.xlsx",
			data:       makeOOXML(t, spreadsheetContentType, "xl/workbook.xml"),
			wantKind:   "spreadsheet",
			wantMIME:   MIMESpreadsheet,
			wantRender: "xlsx",
		},
		{
			name:       "html from content",
			fileName:   "page.data",
			data:       []byte("\n<!doctype html><html><body>safe fixture</body></html>"),
			wantKind:   "html",
			wantMIME:   "text/html",
			wantRender: "html",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifest, err := Inspect(tt.fileName, tt.data)
			if err != nil {
				t.Fatalf("Inspect() error = %v", err)
			}
			if manifest.Kind != tt.wantKind || manifest.MIME != tt.wantMIME {
				t.Fatalf("Inspect() kind/mime = %q/%q, want %q/%q", manifest.Kind, manifest.MIME, tt.wantKind, tt.wantMIME)
			}
			if manifest.Preview.Status != types.ArtifactPreviewReady || manifest.Preview.Renderer != tt.wantRender || manifest.Preview.Reason != "" {
				t.Fatalf("Inspect() preview = %+v, want ready renderer=%q", manifest.Preview, tt.wantRender)
			}
		})
	}
}

func TestInspectBuildsStableIntegrityMetadata(t *testing.T) {
	data := []byte("plain text report")
	manifest, err := Inspect("nested\\quarterly-report.txt", data)
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	wantHash := sha256.Sum256(data)
	if manifest.Entrypoint != "quarterly-report.txt" || manifest.Title != "quarterly-report" {
		t.Fatalf("entrypoint/title = %q/%q", manifest.Entrypoint, manifest.Title)
	}
	if manifest.Size != int64(len(data)) || manifest.SHA256 != hex.EncodeToString(wantHash[:]) {
		t.Fatalf("size/hash = %d/%q", manifest.Size, manifest.SHA256)
	}
	if manifest.Kind != "file" || manifest.MIME != "text/plain" {
		t.Fatalf("kind/mime = %q/%q", manifest.Kind, manifest.MIME)
	}
	if manifest.Preview.Status != types.ArtifactPreviewUnsupported || manifest.Preview.Reason != "unsupported_type" {
		t.Fatalf("preview = %+v", manifest.Preview)
	}
}

func TestInspectDoesNotTrustPreviewExtensions(t *testing.T) {
	tests := []struct {
		name     string
		fileName string
		data     []byte
	}{
		{name: "fake pptx", fileName: "invoice.pptx", data: []byte("this is not a PowerPoint")},
		{name: "fake xlsx", fileName: "budget.xlsx", data: []byte("this is not a workbook")},
		{name: "fake html", fileName: "landing.html", data: []byte("ordinary text without markup")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifest, err := Inspect(tt.fileName, tt.data)
			if err != nil {
				t.Fatalf("Inspect() error = %v", err)
			}
			if manifest.Preview.Status == types.ArtifactPreviewReady {
				t.Fatalf("spoofed extension received ready preview: %+v", manifest)
			}
			if manifest.Kind == "presentation" || manifest.Kind == "spreadsheet" || manifest.Kind == "html" {
				t.Fatalf("spoofed extension received active kind: %+v", manifest)
			}
		})
	}
}

func TestInspectRequiresCanonicalOOXMLDeclarationAndPart(t *testing.T) {
	tests := []struct {
		name string
		data []byte
	}{
		{
			name: "missing canonical part",
			data: makeZIP(t, map[string][]byte{
				"[Content_Types].xml": contentTypesXML(presentationContentType, "/ppt/presentation.xml"),
			}),
		},
		{
			name: "missing declaration",
			data: makeZIP(t, map[string][]byte{
				"[Content_Types].xml":  []byte(`<?xml version="1.0"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"/>`),
				"ppt/presentation.xml": []byte("<p:presentation/>")},
			),
		},
		{
			name: "mime string in unrelated member",
			data: makeZIP(t, map[string][]byte{
				"notes.txt":            []byte(presentationContentType),
				"ppt/presentation.xml": []byte("<p:presentation/>")},
			),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			manifest, err := Inspect("forged.pptx", tt.data)
			if err != nil {
				t.Fatalf("Inspect() error = %v", err)
			}
			if manifest.Kind != "archive" || manifest.Preview.Status != types.ArtifactPreviewUnsupported {
				t.Fatalf("forged OOXML received preview: %+v", manifest)
			}
		})
	}
}

func TestInspectRejectsInvalidAndOverLimitArchives(t *testing.T) {
	t.Run("invalid zip", func(t *testing.T) {
		_, err := Inspect("broken.pptx", []byte("PK\x03\x04not-a-zip"))
		if !errors.Is(err, ErrInvalidArchive) {
			t.Fatalf("Inspect() error = %v, want ErrInvalidArchive", err)
		}
	})

	t.Run("too many entries", func(t *testing.T) {
		data := makeZIP(t, map[string][]byte{"a": nil, "b": nil, "c": nil})
		_, err := InspectWithLimits("many.zip", data, Limits{MaxZIPEntries: 2})
		if !errors.Is(err, ErrUnsafeArchive) {
			t.Fatalf("InspectWithLimits() error = %v, want ErrUnsafeArchive", err)
		}
	})

	t.Run("declared expansion", func(t *testing.T) {
		data := makeZIP(t, map[string][]byte{"large.txt": bytes.Repeat([]byte("x"), 64)})
		_, err := InspectWithLimits("bomb.zip", data, Limits{MaxZIPExpandedBytes: 32})
		if !errors.Is(err, ErrUnsafeArchive) {
			t.Fatalf("InspectWithLimits() error = %v, want ErrUnsafeArchive", err)
		}
	})

	t.Run("content types member", func(t *testing.T) {
		data := makeOOXML(t, presentationContentType, "ppt/presentation.xml")
		_, err := InspectWithLimits("large-metadata.pptx", data, Limits{MaxContentTypesSize: 32})
		if !errors.Is(err, ErrUnsafeArchive) {
			t.Fatalf("InspectWithLimits() error = %v, want ErrUnsafeArchive", err)
		}
	})
}

func TestInspectUsesExtensionOnlyForUnknownNonPreviewContent(t *testing.T) {
	manifest, err := Inspect("opaque.json", []byte{0, 1, 2, 3, 4, 5})
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if manifest.MIME != "application/json" {
		t.Fatalf("MIME = %q, want application/json extension fallback", manifest.MIME)
	}
}

func makeOOXML(t *testing.T, contentType, part string) []byte {
	t.Helper()
	return makeZIP(t, map[string][]byte{
		"[Content_Types].xml": contentTypesXML(contentType, "/"+part),
		part:                  []byte("<?xml version=\"1.0\"?><root/>")},
	)
}

func contentTypesXML(contentType, partName string) []byte {
	return []byte(fmt.Sprintf(
		`<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Override PartName="%s" ContentType="%s"/></Types>`,
		partName,
		contentType,
	))
}

func makeZIP(t *testing.T, members map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range members {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("Create(%q): %v", name, err)
		}
		if _, err := w.Write(data); err != nil {
			t.Fatalf("Write(%q): %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close(): %v", err)
	}
	return buf.Bytes()
}

func TestSafeEntrypointNeverContainsParentPath(t *testing.T) {
	manifest, err := Inspect("../../reports\\final.txt", []byte("ok"))
	if err != nil {
		t.Fatalf("Inspect() error = %v", err)
	}
	if strings.Contains(manifest.Entrypoint, "/") || strings.Contains(manifest.Entrypoint, "\\") || manifest.Entrypoint != "final.txt" {
		t.Fatalf("unsafe entrypoint = %q", manifest.Entrypoint)
	}
}
