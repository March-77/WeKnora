package githubplugin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	defaultGitHubAPI = "https://api.github.com"
	maxAPIResponse   = 16 << 20
	maxBlobBytes     = 8 << 20
)

type treeEntry struct {
	Path string `json:"path"`
	Type string `json:"type"`
	SHA  string `json:"sha"`
	Size int64  `json:"size"`
}

type treeResponse struct {
	SHA       string      `json:"sha"`
	Truncated bool        `json:"truncated"`
	Tree      []treeEntry `json:"tree"`
}

type blobResponse struct {
	SHA      string `json:"sha"`
	Encoding string `json:"encoding"`
	Content  string `json:"content"`
	Size     int64  `json:"size"`
}

type githubAPI struct {
	baseURL    *url.URL
	httpClient *http.Client
	sleep      func(context.Context, time.Duration) error
	maxRetries int
}

func newGitHubAPI(rawURL string, client *http.Client) (*githubAPI, error) {
	if strings.TrimSpace(rawURL) == "" {
		rawURL = defaultGitHubAPI
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return nil, errors.New("invalid GitHub API base URL")
	}
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	return &githubAPI{
		baseURL: parsed, httpClient: client, maxRetries: 3,
		sleep: func(ctx context.Context, delay time.Duration) error {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-timer.C:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		},
	}, nil
}

func (a *githubAPI) getTree(
	ctx context.Context, cfg datasourceConfig, token []byte, etag string,
) (*treeResponse, string, bool, error) {
	path := fmt.Sprintf("/repos/%s/%s/git/trees/%s?recursive=1",
		url.PathEscape(cfg.Settings.Owner), url.PathEscape(cfg.Settings.Repository), url.PathEscape(cfg.Settings.normalizedRef()))
	var response treeResponse
	status, headers, err := a.getJSON(ctx, path, token, etag, &response)
	if err != nil {
		return nil, "", false, err
	}
	if status == http.StatusNotModified {
		return nil, etag, true, nil
	}
	if response.Truncated {
		return nil, "", false, errors.New("GitHub recursive tree was truncated; narrow the repository or ref")
	}
	if response.SHA == "" {
		return nil, "", false, errors.New("GitHub tree response omitted sha")
	}
	return &response, headers.Get("ETag"), false, nil
}

func (a *githubAPI) getBlob(
	ctx context.Context, cfg datasourceConfig, token []byte, sha string,
) ([]byte, error) {
	path := fmt.Sprintf("/repos/%s/%s/git/blobs/%s",
		url.PathEscape(cfg.Settings.Owner), url.PathEscape(cfg.Settings.Repository), url.PathEscape(sha))
	var response blobResponse
	_, _, err := a.getJSON(ctx, path, token, "", &response)
	if err != nil {
		return nil, err
	}
	if response.SHA != sha || response.Encoding != "base64" || response.Size < 0 || response.Size > maxBlobBytes {
		return nil, errors.New("GitHub blob response failed integrity or size validation")
	}
	encoded := strings.ReplaceAll(response.Content, "\n", "")
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || int64(len(decoded)) != response.Size || len(decoded) > maxBlobBytes {
		return nil, errors.New("GitHub blob content failed base64 or size validation")
	}
	return decoded, nil
}

func (a *githubAPI) checkRepository(ctx context.Context, cfg datasourceConfig, token []byte) error {
	path := fmt.Sprintf("/repos/%s/%s", url.PathEscape(cfg.Settings.Owner), url.PathEscape(cfg.Settings.Repository))
	var response struct {
		FullName string `json:"full_name"`
	}
	_, _, err := a.getJSON(ctx, path, token, "", &response)
	if err != nil {
		return err
	}
	if response.FullName == "" {
		return errors.New("GitHub repository response omitted full_name")
	}
	return nil
}

func (a *githubAPI) getJSON(
	ctx context.Context, path string, token []byte, etag string, target any,
) (int, http.Header, error) {
	endpoint := a.baseURL.ResolveReference(&url.URL{Path: strings.Split(path, "?")[0]})
	if queryIndex := strings.IndexByte(path, '?'); queryIndex >= 0 {
		endpoint.RawQuery = path[queryIndex+1:]
	}
	for attempt := 0; attempt <= a.maxRetries; attempt++ {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint.String(), nil)
		if err != nil {
			return 0, nil, err
		}
		request.Header.Set("Accept", "application/vnd.github+json")
		request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
		request.Header.Set("User-Agent", "weknora-plugin-github/1.0")
		if len(token) > 0 {
			request.Header.Set("Authorization", "Bearer "+string(token))
		}
		if etag != "" {
			request.Header.Set("If-None-Match", etag)
		}
		response, err := a.httpClient.Do(request)
		if err != nil {
			return 0, nil, fmt.Errorf("GitHub API request failed: %w", err)
		}
		body, readErr := io.ReadAll(io.LimitReader(response.Body, maxAPIResponse+1))
		_ = response.Body.Close()
		if readErr != nil || len(body) > maxAPIResponse {
			return 0, nil, errors.New("GitHub API response exceeded limit")
		}
		if response.StatusCode == http.StatusNotModified {
			return response.StatusCode, response.Header.Clone(), nil
		}
		if (response.StatusCode == http.StatusTooManyRequests ||
			(response.StatusCode == http.StatusForbidden && response.Header.Get("X-RateLimit-Remaining") == "0")) && attempt < a.maxRetries {
			if err := a.sleep(ctx, retryDelay(response.Header, attempt)); err != nil {
				return 0, nil, err
			}
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			return response.StatusCode, response.Header.Clone(), fmt.Errorf("GitHub API returned HTTP %d", response.StatusCode)
		}
		if target != nil && len(bytes.TrimSpace(body)) > 0 {
			decoder := json.NewDecoder(bytes.NewReader(body))
			if err := decoder.Decode(target); err != nil {
				return response.StatusCode, response.Header.Clone(), errors.New("decode GitHub API response")
			}
		}
		return response.StatusCode, response.Header.Clone(), nil
	}
	return 0, nil, errors.New("GitHub API retry budget exhausted")
}

func retryDelay(headers http.Header, attempt int) time.Duration {
	if seconds, err := strconv.Atoi(headers.Get("Retry-After")); err == nil && seconds >= 0 {
		return min(time.Duration(seconds)*time.Second, 30*time.Second)
	}
	if unix, err := strconv.ParseInt(headers.Get("X-RateLimit-Reset"), 10, 64); err == nil {
		if delay := time.Until(time.Unix(unix, 0)); delay > 0 {
			return min(delay, 30*time.Second)
		}
	}
	return min(time.Duration(1<<attempt)*250*time.Millisecond, 5*time.Second)
}
