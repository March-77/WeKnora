package service

import (
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/sandbox"
)

const (
	// SandboxStudioMaxPathBytes bounds user-controlled provider paths before
	// they reach a remote filesystem API. The workspace itself is deliberately
	// small, so accepting platform PATH_MAX-sized values only creates avoidable
	// allocation and logging pressure.
	SandboxStudioMaxPathBytes = 4096
	sandboxStudioMaxDecodes   = 8
)

var (
	ErrSandboxStudioInvalidPath = errors.New("sandbox studio: invalid path")
	ErrSandboxStudioPathEscape  = errors.New("sandbox studio: path escapes output root")
)

// ResolveSandboxStudioPath converts an untrusted URL/path value to the
// provider-facing absolute path rooted at /workspace/output.
//
// It intentionally decodes more than once. Depending on whether a value came
// from a query parameter, JSON body, or a reverse proxy, it may already have
// been decoded once; traversal checks therefore run only after the value has
// reached a stable representation. Canonical/symlink containment is a second,
// provider-side check performed immediately before the filesystem operation.
func ResolveSandboxStudioPath(raw string, allowRoot bool) (string, error) {
	decoded := strings.TrimSpace(raw)
	if decoded == "" || decoded == "." {
		if allowRoot {
			return sandbox.SessionOutputRoot, nil
		}
		return "", fmt.Errorf("%w: empty path", ErrSandboxStudioInvalidPath)
	}

	var stable bool
	for i := 0; i < sandboxStudioMaxDecodes; i++ {
		next, err := url.PathUnescape(decoded)
		if err != nil {
			return "", fmt.Errorf("%w: malformed URL encoding", ErrSandboxStudioInvalidPath)
		}
		if next == decoded {
			stable = true
			break
		}
		decoded = next
	}
	if !stable {
		return "", fmt.Errorf("%w: excessive URL encoding", ErrSandboxStudioInvalidPath)
	}
	if decoded == "" || len(decoded) > SandboxStudioMaxPathBytes || !utf8.ValidString(decoded) {
		return "", fmt.Errorf("%w: invalid length or encoding", ErrSandboxStudioInvalidPath)
	}
	if strings.IndexByte(decoded, 0) >= 0 || strings.Contains(decoded, "\\") {
		return "", fmt.Errorf("%w: forbidden character", ErrSandboxStudioInvalidPath)
	}
	for _, r := range decoded {
		if r < 0x20 || r == 0x7f {
			return "", fmt.Errorf("%w: control character", ErrSandboxStudioInvalidPath)
		}
	}

	// Clients may send either a root-relative path (reports/a.xlsx) or the
	// canonical workspace path returned by the API. No other absolute path is
	// accepted.
	if path.IsAbs(decoded) {
		if decoded == sandbox.SessionOutputRoot {
			if allowRoot {
				return decoded, nil
			}
			return "", fmt.Errorf("%w: root is not an object", ErrSandboxStudioInvalidPath)
		}
		prefix := sandbox.SessionOutputRoot + "/"
		if !strings.HasPrefix(decoded, prefix) {
			return "", ErrSandboxStudioPathEscape
		}
		decoded = strings.TrimPrefix(decoded, prefix)
	}

	// Reject traversal before path.Clean: cleaning first would erase evidence
	// that a caller supplied '..'. Empty and '.' components are harmless.
	for _, part := range strings.Split(decoded, "/") {
		if part == ".." {
			return "", ErrSandboxStudioPathEscape
		}
	}
	clean := path.Clean(decoded)
	if clean == "." || clean == "" {
		if allowRoot {
			return sandbox.SessionOutputRoot, nil
		}
		return "", fmt.Errorf("%w: root is not an object", ErrSandboxStudioInvalidPath)
	}
	resolved := path.Join(sandbox.SessionOutputRoot, clean)
	if !sandboxStudioPathWithinRoot(resolved) {
		return "", ErrSandboxStudioPathEscape
	}
	return resolved, nil
}

func sandboxStudioPathWithinRoot(candidate string) bool {
	clean := path.Clean(candidate)
	return clean == sandbox.SessionOutputRoot ||
		strings.HasPrefix(clean, sandbox.SessionOutputRoot+"/")
}
