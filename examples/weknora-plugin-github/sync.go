package githubplugin

import (
	"context"
	"fmt"
	"mime"
	"path/filepath"
	"slices"
	"strings"
	"time"

	pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
	pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
)

func (s *Service) syncRepository(
	ctx context.Context,
	config datasourceConfig,
	token []byte,
	previous *Cursor,
	emitter *pluginsdk.SyncEmitter,
) (int, error) {
	previousETag := ""
	if previous != nil {
		previousETag = previous.TreeETag
	}
	tree, etag, notModified, err := s.api.getTree(ctx, config, token, previousETag)
	if err != nil {
		return 0, err
	}
	if notModified {
		cursorJSON, err := encodeCursor(previous)
		if err != nil {
			return 0, err
		}
		_, err = emitter.EmitCheckpoint(cursorJSON, previous.TreeSHA)
		return 0, err
	}

	currentBlobs := make(map[string]string)
	entries := make(map[string]treeEntry)
	for _, entry := range tree.Tree {
		if entry.Type != "blob" || entry.Path == "" || entry.SHA == "" || entry.Size < 0 || entry.Size > maxBlobBytes {
			continue
		}
		currentBlobs[entry.Path] = entry.SHA
		entries[entry.Path] = entry
	}
	previousBlobs := map[string]string{}
	if previous != nil {
		previousBlobs = previous.Blobs
	}
	changed := make([]string, 0)
	for path, sha := range currentBlobs {
		if previousBlobs[path] != sha {
			changed = append(changed, path)
		}
	}
	deleted := make([]string, 0)
	for path := range previousBlobs {
		if _, exists := currentBlobs[path]; !exists {
			deleted = append(deleted, path)
		}
	}
	slices.Sort(changed)
	slices.Sort(deleted)

	emitted := 0
	for _, path := range changed {
		entry := entries[path]
		content, err := s.api.getBlob(ctx, config, token, entry.SHA)
		if err != nil {
			return emitted, fmt.Errorf("fetch GitHub blob %q: %w", path, err)
		}
		if _, err := emitter.EmitItem(&pluginv1.FetchedItem{
			ExternalId: sourceID(config, path), Title: filepath.Base(path), Content: content,
			ContentType: contentType(path), FileName: filepath.Base(path),
			Url:             repositoryURL(config) + "/blob/" + config.Settings.normalizedRef() + "/" + path,
			UpdatedAtUnixMs: time.Now().UnixMilli(), SourceResourceId: repositoryID(config),
			Metadata: map[string]string{"path": path, "blob_sha": entry.SHA, "tree_sha": tree.SHA},
		}); err != nil {
			return emitted, err
		}
		emitted++
	}
	for _, path := range deleted {
		if _, err := emitter.EmitItem(&pluginv1.FetchedItem{
			ExternalId: sourceID(config, path), Title: filepath.Base(path), FileName: filepath.Base(path),
			IsDeleted: true, SourceResourceId: repositoryID(config),
			Metadata: map[string]string{"path": path, "previous_blob_sha": previousBlobs[path], "tree_sha": tree.SHA},
		}); err != nil {
			return emitted, err
		}
		emitted++
	}

	next := &Cursor{
		Version: cursorVersion, Owner: config.Settings.Owner, Repo: config.Settings.Repository,
		Ref: config.Settings.normalizedRef(), TreeSHA: tree.SHA, TreeETag: etag, Blobs: currentBlobs,
	}
	cursorJSON, err := encodeCursor(next)
	if err != nil {
		return emitted, err
	}
	if _, err := emitter.EmitCheckpoint(cursorJSON, tree.SHA); err != nil {
		return emitted, err
	}
	return emitted, nil
}

func repositoryID(config datasourceConfig) string {
	return config.Settings.Owner + "/" + config.Settings.Repository
}

func sourceID(config datasourceConfig, path string) string {
	return repositoryID(config) + ":" + path
}

func repositoryURL(config datasourceConfig) string {
	return "https://github.com/" + repositoryID(config)
}

func contentType(path string) string {
	if value := mime.TypeByExtension(strings.ToLower(filepath.Ext(path))); value != "" {
		return value
	}
	return "application/octet-stream"
}
