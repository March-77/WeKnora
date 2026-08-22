#!/usr/bin/env bash
set -euo pipefail

project_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tool_dir="${project_root}/.tmp/plugin-proto-tools"
proto_dir="${project_root}/api/plugin/v1"
protoc_version="29.3"

mkdir -p "${tool_dir}"
if [[ ! -x "${tool_dir}/protoc-gen-go" ]]; then
  GOBIN="${tool_dir}" go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.11
fi
if [[ ! -x "${tool_dir}/protoc-gen-go-grpc" ]]; then
  GOBIN="${tool_dir}" go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.6.1
fi

case "$(uname -s)-$(uname -m)" in
  Darwin-arm64) asset="protoc-${protoc_version}-osx-aarch_64.zip"; checksum="2b8a3403cd097f95f3ba656e14b76c732b6b26d7f183330b11e36ef2bc028765" ;;
  Darwin-x86_64) asset="protoc-${protoc_version}-osx-x86_64.zip"; checksum="9a788036d8f9854f7b03c305df4777cf0e54e5b081e25bf15252da87e0e90875" ;;
  Linux-x86_64) asset="protoc-${protoc_version}-linux-x86_64.zip"; checksum="3e866620c5be27664f3d2fa2d656b5f3e09b5152b42f1bedbf427b333e90021a" ;;
  Linux-aarch64|Linux-arm64) asset="protoc-${protoc_version}-linux-aarch_64.zip"; checksum="6427349140e01f06e049e707a58709a4f221ae73ab9a0425bc4a00c8d0e1ab32" ;;
  *) echo "unsupported protoc platform: $(uname -s)-$(uname -m)" >&2; exit 1 ;;
esac

protoc_home="${tool_dir}/protoc-${protoc_version}"
if [[ ! -x "${protoc_home}/bin/protoc" ]]; then
  download_dir="$(mktemp -d "${TMPDIR:-/tmp}/knoraplug-protoc.XXXXXX")"
  trap 'rm -rf "${download_dir}"' EXIT
  curl -fsSL "https://github.com/protocolbuffers/protobuf/releases/download/v${protoc_version}/${asset}" \
    -o "${download_dir}/${asset}"
  actual="$(shasum -a 256 "${download_dir}/${asset}" | awk '{print $1}')"
  if [[ "${actual}" != "${checksum}" ]]; then
    echo "protoc checksum mismatch: got ${actual}" >&2
    exit 1
  fi
  mkdir -p "${protoc_home}"
  unzip -q "${download_dir}/${asset}" -d "${protoc_home}"
fi

PATH="${tool_dir}:${PATH}" "${protoc_home}/bin/protoc" \
  -I "${proto_dir}" \
  --go_out="${proto_dir}" \
  --go_opt=paths=source_relative \
  --go-grpc_out="${proto_dir}" \
  --go-grpc_opt=paths=source_relative \
  "${proto_dir}/plugin.proto"

echo "generated ${proto_dir}/plugin.pb.go and ${proto_dir}/plugin_grpc.pb.go"
