#!/usr/bin/env bash
# Pin the two layer trees independently. No private clone or working-copy changes.
set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd)
repo=${CF_TEST_LAYERS:-"$here/../../../../../layers"}
revision=492a748a7c282e992728f944e7031e4b1d28f9a3
ref=$(git -C "$repo" rev-parse --verify HEAD 2>/dev/null || true)
if [[ -z "$ref" ||
      $(git -C "$repo" rev-parse --verify "$ref:content" 2>/dev/null || true) != 0bf9e57fe0af1ea1c5c843cdc509862f5b8c6c19 ||
      $(git -C "$repo" rev-parse --verify "$ref:database" 2>/dev/null || true) != 527063cf11c40785cb31fa7bed3c2eaac9a9d79e ]]; then
  echo "Set CF_TEST_LAYERS to a layers checkout with content and database from $revision." >&2
  exit 1
fi

stage=$(mktemp -d "$here/.layers.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
git -C "$repo" archive "$ref" -- content database | tar -xf - -C "$stage"
cd "$here"
bun install --ignore-scripts --frozen-lockfile
rm -rf .layers
mv "$stage" .layers
