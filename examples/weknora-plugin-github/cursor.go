package githubplugin

import (
	"encoding/json"
	"errors"
)

const cursorVersion = 1

type Cursor struct {
	Version  int               `json:"version"`
	Owner    string            `json:"owner"`
	Repo     string            `json:"repo"`
	Ref      string            `json:"ref"`
	TreeSHA  string            `json:"tree_sha"`
	TreeETag string            `json:"tree_etag,omitempty"`
	Blobs    map[string]string `json:"blobs"`
}

func decodeCursor(data []byte, cfg datasourceConfig) (*Cursor, error) {
	if len(data) == 0 || string(data) == "null" {
		return nil, nil
	}
	var cursor Cursor
	if err := json.Unmarshal(data, &cursor); err != nil {
		return nil, errors.New("invalid GitHub sync cursor")
	}
	if cursor.Version != cursorVersion || cursor.Owner != cfg.Settings.Owner ||
		cursor.Repo != cfg.Settings.Repository || cursor.Ref != cfg.Settings.normalizedRef() {
		return nil, errors.New("GitHub sync cursor does not match datasource configuration")
	}
	if cursor.Blobs == nil {
		cursor.Blobs = map[string]string{}
	}
	return &cursor, nil
}

func encodeCursor(cursor *Cursor) ([]byte, error) {
	return json.Marshal(cursor)
}
