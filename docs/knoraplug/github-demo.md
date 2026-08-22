# GitHub plugin demo

The example is a standalone nested module at
[`examples/weknora-plugin-github`](../../examples/weknora-plugin-github). It
contains no main-repository GitHub special case and imports only public KnoraPlug
packages.

## Automated proof

```bash
cd examples/weknora-plugin-github
go test -race ./... -count=1
```

`TestIncrementalSyncFetchesTenThenOnlyOneChangedBlob` uses a deterministic
GitHub API fixture:

1. first tree contains ten Markdown blobs: ten blob fetches and ten items;
2. one path gets a new immutable blob SHA;
3. incremental sync with the first cursor fetches and emits exactly one blob;
4. the other nine are skipped and the final checkpoint covers the one item.

Other tests prove deletion tombstones without blob fetch, ETag 304 no-op,
bounded rate-limit retry, no checkpoint after send failure, secret zeroing, and
the complete public contract.

## Build and install

```bash
cd examples/weknora-plugin-github
docker build -t ghcr.io/your-org/weknora-plugin-github:1.0.0 .
docker push ghcr.io/your-org/weknora-plugin-github:1.0.0
docker buildx imagetools inspect ghcr.io/your-org/weknora-plugin-github:1.0.0
```

Replace the example digest in `plugin.yaml`, then install with a SystemAdmin token:

```bash
curl -fsS -X POST "$WEKNORA_URL/api/v1/system/admin/plugins/install" \
  -H "Authorization: Bearer $WEKNORA_TOKEN" \
  -H 'Content-Type: application/json' \
  --data-binary @install-request.json
```

`install-request.json` contains escaped `manifest_yaml`, the contents of
`config.schema.json`, a workspace ID, an instance name, and `{}` as non-secret
instance runtime config. The Plugin Management page provides the same flow.

Start the created instance, then create the ordinary datasource record so its
credentials use WeKnora's existing encrypted storage:

```json
{
  "knowledge_base_id": "<kb-uuid>",
  "name": "GitHub repository",
  "type": "github_plugin",
  "config": {
    "type": "github_plugin",
    "settings": {"owner": "Tencent", "repository": "WeKnora", "ref": "main"},
    "credentials": {"token": "<github-token>"}
  },
  "sync_mode": "incremental",
  "sync_deletions": true,
  "status": "active"
}
```

The adapter sends only `type/resource_ids/settings` to PluginService and turns
the encrypted token into a HostService handle. `api.github.com` is reachable
only through the trusted allowlist proxy.

## Zero-main-diff evidence

Copy the nested module to a temporary standalone repository and run its tests:

```bash
tmp_dir=$(mktemp -d)
cp -R examples/weknora-plugin-github "$tmp_dir/plugin"
git diff --exit-code
(cd "$tmp_dir/plugin" && go test ./... -count=1)
```

The root `git diff` remains unchanged by building or testing the external module;
installation is data/API state, not a source edit.
