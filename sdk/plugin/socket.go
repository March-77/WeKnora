package plugin

import (
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"unicode"
)

const maxUnixSocketPathBytes = 103

func parseUnixSocketPath(value, source string) (string, error) {
	if value == "" {
		return "", fmt.Errorf("%s is required", source)
	}
	if strings.TrimSpace(value) != value {
		return "", fmt.Errorf("%s must not contain surrounding whitespace", source)
	}
	if strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return "", fmt.Errorf("%s contains control characters", source)
	}

	path := value
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil {
			return "", fmt.Errorf("parse %s: invalid Unix socket URL", source)
		}
		if u.Scheme != "unix" || u.Host != "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" {
			return "", fmt.Errorf("%s must be an absolute path or unix:///absolute/path", source)
		}
		path = u.Path
	}

	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("%s must resolve to an absolute path", source)
	}
	if filepath.Clean(path) != path {
		return "", fmt.Errorf("%s must be a clean path", source)
	}
	if len([]byte(path)) > maxUnixSocketPathBytes {
		return "", fmt.Errorf("%s exceeds the portable Unix socket path limit", source)
	}
	return path, nil
}

func validateIdentifier(value, source string) error {
	if value == "" {
		return fmt.Errorf("%s is required", source)
	}
	if len(value) > 128 {
		return fmt.Errorf("%s is too long", source)
	}
	for i, r := range value {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		if i > 0 && (r == '-' || r == '_' || r == '.' || r == ':') {
			continue
		}
		return fmt.Errorf("%s contains an invalid character", source)
	}
	return nil
}

func validateSecretName(name string) error {
	if name == "" {
		return errors.New("secret name is required")
	}
	if len(name) > 128 {
		return errors.New("secret name is too long")
	}
	for i, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			continue
		}
		if i > 0 && (r == '-' || r == '_' || r == '.' || r == '/') {
			continue
		}
		return errors.New("secret name contains an invalid character")
	}
	return nil
}
