#!/usr/bin/env bash
set -euo pipefail

repo_root="$(git rev-parse --show-toplevel)"
# Last Node backend revision, before the Go migration. Override only deliberately.
reference_ref="${NODE_REFERENCE_REF:-76b6e44f8486dd72b609d1b6ce261632900cacb6}"
reference_dir="$(mktemp -d /tmp/smartlock-node-reference.XXXXXX)"
trap 'rm -rf -- "$reference_dir"' EXIT

git -C "$repo_root" archive "$reference_ref" server | tar -x -C "$reference_dir"
if [[ -n "${NODE_REFERENCE_NODE_MODULES:-}" ]]; then
  ln -s "$(realpath "$NODE_REFERENCE_NODE_MODULES")" "$reference_dir/server/node_modules"
else
  npm --prefix "$reference_dir/server" ci --no-audit --no-fund
fi
cd "$repo_root/server"
SMARTLOCK_NODE_REFERENCE_DIR="$reference_dir/server" go test -race -count=1 -timeout 120s -run '^TestNodeParity$' -v ./cmd/api
