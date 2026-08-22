// Package artifact derives safe, storage-independent metadata for files
// produced by sandbox skills.
package artifact

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"

	"github.com/Tencent/WeKnora/internal/types"
)

const (
	MIMEPresentation = "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	MIMESpreadsheet  = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"

	presentationContentType = "application/vnd.openxmlformats-officedocument.presentationml.presentation.main+xml"
	spreadsheetContentType  = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"

	defaultMaxZIPEntries       = 4096
	defaultMaxZIPExpandedBytes = 512 * 1024 * 1024
	defaultMaxContentTypesSize = 1024 * 1024
)

var (
	// ErrInvalidArchive indicates bytes that advertise a ZIP signature but do
	// not form a readable ZIP central directory.
	ErrInvalidArchive = errors.New("invalid artifact archive")
	// ErrUnsafeArchive indicates an archive that exceeds an inspection bound.
	// Callers must reject it rather than persist or preview it.
	ErrUnsafeArchive = errors.New("unsafe artifact archive")
)

// Limits bounds ZIP inspection before any member is decompressed. Zero values
// select the package defaults.
type Limits struct {
	MaxZIPEntries       int
	MaxZIPExpandedBytes uint64
	MaxContentTypesSize uint64
}

// DefaultLimits returns conservative limits for OOXML metadata inspection.
func DefaultLimits() Limits {
	return Limits{
		MaxZIPEntries:       defaultMaxZIPEntries,
		MaxZIPExpandedBytes: defaultMaxZIPExpandedBytes,
		MaxContentTypesSize: defaultMaxContentTypesSize,
	}
}

// Inspect derives a manifest from the file bytes. Active preview formats are
// content-authenticated: a filename extension alone can never make a file an
// HTML, PowerPoint, or Excel preview.
func Inspect(fileName string, data []byte) (*types.ArtifactManifest, error) {
	return InspectWithLimits(fileName, data, Limits{})
}

// InspectWithLimits is Inspect with caller-supplied safety limits. It is
// exported so boundary behavior can be verified without constructing huge
// fixtures.
func InspectWithLimits(fileName string, data []byte, limits Limits) (*types.ArtifactManifest, error) {
	limits = effectiveLimits(limits)
	entrypoint := safeEntrypoint(fileName)
	title := strings.TrimSuffix(entrypoint, path.Ext(entrypoint))
	if strings.TrimSpace(title) == "" {
		title = entrypoint
	}
	if strings.TrimSpace(title) == "" {
		title = "artifact"
	}

	manifest := &types.ArtifactManifest{
		Kind:       "file",
		MIME:       detectedMIME(entrypoint, data),
		Title:      title,
		Entrypoint: entrypoint,
		Size:       int64(len(data)),
		SHA256:     sha256Hex(data),
		Preview: types.ArtifactPreview{
			Status: types.ArtifactPreviewUnsupported,
			Reason: "unsupported_type",
		},
	}

	if isZIP(data) {
		format, err := inspectOOXML(data, limits)
		if err != nil {
			return nil, err
		}
		switch format {
		case "presentation":
			manifest.Kind = "presentation"
			manifest.MIME = MIMEPresentation
			manifest.Preview = types.ArtifactPreview{
				Renderer: "pptx",
				Status:   types.ArtifactPreviewReady,
			}
		case "spreadsheet":
			manifest.Kind = "spreadsheet"
			manifest.MIME = MIMESpreadsheet
			manifest.Preview = types.ArtifactPreview{
				Renderer: "xlsx",
				Status:   types.ArtifactPreviewReady,
			}
		default:
			manifest.Kind = "archive"
			manifest.MIME = "application/zip"
		}
		return manifest, nil
	}

	if manifest.MIME == "text/html" {
		manifest.Kind = "html"
		manifest.Preview = types.ArtifactPreview{
			Renderer: "html",
			Status:   types.ArtifactPreviewReady,
		}
	}

	return manifest, nil
}

func effectiveLimits(in Limits) Limits {
	out := in
	if out.MaxZIPEntries <= 0 {
		out.MaxZIPEntries = defaultMaxZIPEntries
	}
	if out.MaxZIPExpandedBytes == 0 {
		out.MaxZIPExpandedBytes = defaultMaxZIPExpandedBytes
	}
	if out.MaxContentTypesSize == 0 {
		out.MaxContentTypesSize = defaultMaxContentTypesSize
	}
	return out
}

func inspectOOXML(data []byte, limits Limits) (string, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidArchive, err)
	}
	if len(zr.File) > limits.MaxZIPEntries {
		return "", fmt.Errorf("%w: entries=%d limit=%d", ErrUnsafeArchive, len(zr.File), limits.MaxZIPEntries)
	}

	var expanded uint64
	var contentTypesFile *zip.File
	hasPresentationPart := false
	hasSpreadsheetPart := false
	for _, member := range zr.File {
		if member.UncompressedSize64 > limits.MaxZIPExpandedBytes-expanded {
			return "", fmt.Errorf("%w: declared expanded bytes exceed %d", ErrUnsafeArchive, limits.MaxZIPExpandedBytes)
		}
		expanded += member.UncompressedSize64
		switch member.Name {
		case "[Content_Types].xml":
			if contentTypesFile != nil {
				return "", fmt.Errorf("%w: duplicate [Content_Types].xml", ErrInvalidArchive)
			}
			contentTypesFile = member
		case "ppt/presentation.xml":
			hasPresentationPart = true
		case "xl/workbook.xml":
			hasSpreadsheetPart = true
		}
	}

	if contentTypesFile == nil {
		return "", nil
	}
	if contentTypesFile.UncompressedSize64 > limits.MaxContentTypesSize {
		return "", fmt.Errorf("%w: [Content_Types].xml bytes=%d limit=%d", ErrUnsafeArchive, contentTypesFile.UncompressedSize64, limits.MaxContentTypesSize)
	}

	contentTypes, err := readZIPMember(contentTypesFile, limits.MaxContentTypesSize)
	if err != nil {
		return "", fmt.Errorf("%w: read [Content_Types].xml: %v", ErrInvalidArchive, err)
	}
	declaresPresentation, declaresSpreadsheet, err := parseOOXMLContentTypes(contentTypes)
	if err != nil {
		return "", fmt.Errorf("%w: parse [Content_Types].xml: %v", ErrInvalidArchive, err)
	}

	// Requiring both the declaration and the canonical package part prevents a
	// generic ZIP with a forged filename or stray MIME string being upgraded.
	switch {
	case declaresPresentation && hasPresentationPart && !declaresSpreadsheet:
		return "presentation", nil
	case declaresSpreadsheet && hasSpreadsheetPart && !declaresPresentation:
		return "spreadsheet", nil
	default:
		return "", nil
	}
}

func readZIPMember(member *zip.File, max uint64) ([]byte, error) {
	r, err := member.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()

	// The declared size is checked first, and this independent limiter protects
	// against a corrupt stream that expands beyond its central-directory claim.
	limited := io.LimitReader(r, int64(max)+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if uint64(len(data)) > max {
		return nil, fmt.Errorf("member exceeds %d bytes", max)
	}
	return data, nil
}

func parseOOXMLContentTypes(data []byte) (presentation, spreadsheet bool, err error) {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	for {
		token, tokenErr := decoder.Token()
		if errors.Is(tokenErr, io.EOF) {
			return presentation, spreadsheet, nil
		}
		if tokenErr != nil {
			return false, false, tokenErr
		}
		start, ok := token.(xml.StartElement)
		if !ok || start.Name.Local != "Override" {
			continue
		}
		var partName, contentType string
		for _, attr := range start.Attr {
			switch attr.Name.Local {
			case "PartName":
				partName = attr.Value
			case "ContentType":
				contentType = attr.Value
			}
		}
		switch {
		case partName == "/ppt/presentation.xml" && contentType == presentationContentType:
			presentation = true
		case partName == "/xl/workbook.xml" && contentType == spreadsheetContentType:
			spreadsheet = true
		}
	}
}

func detectedMIME(fileName string, data []byte) string {
	detected := http.DetectContentType(data)
	base, _, err := mime.ParseMediaType(detected)
	if err == nil && base != "" {
		detected = strings.ToLower(base)
	}

	// An extension is only a fallback when sniffing found no useful type. The
	// active preview extensions are deliberately excluded so renamed bytes can
	// never opt into browser/Office rendering.
	if detected == "application/octet-stream" {
		ext := strings.ToLower(path.Ext(fileName))
		if ext != ".pptx" && ext != ".xlsx" && ext != ".html" && ext != ".htm" {
			if byExt := mime.TypeByExtension(ext); byExt != "" {
				if parsed, _, parseErr := mime.ParseMediaType(byExt); parseErr == nil {
					detected = strings.ToLower(parsed)
				}
			}
		}
	}
	return detected
}

func isZIP(data []byte) bool {
	if len(data) < 4 || data[0] != 'P' || data[1] != 'K' {
		return false
	}
	return (data[2] == 3 && data[3] == 4) ||
		(data[2] == 5 && data[3] == 6) ||
		(data[2] == 7 && data[3] == 8)
}

func safeEntrypoint(fileName string) string {
	entrypoint := path.Base(strings.ReplaceAll(fileName, "\\", "/"))
	if entrypoint == "." || entrypoint == "/" || entrypoint == "" {
		return "artifact"
	}
	return entrypoint
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
