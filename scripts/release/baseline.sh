#!/usr/bin/env bash
# Retain a native pre-switch launcher with its own UI, even after a new Nuxt build.
set -euo pipefail

cd "$(dirname "$0")/../.."
previous=75e157c16e6c090517f8b4eaa0b6f203f089579a
out=${1:?Provide a new output path for the pre-switch launcher}
[[ $out == /* || $out == ?:/* ]] || out="$PWD/$out"
[[ ! -e $out ]] || { echo "Refusing to overwrite $out" >&2; exit 1; }
scratch=$(mktemp -d)
trap 'rm -rf "$scratch"' EXIT
git archive "$previous" -- go.mod go.sum main.go ui_runtime.go internal | tar -xf - -C "$scratch"
(
  cd "$scratch"
  CGO_ENABLED=0 go build -mod=readonly -trimpath -o "$out" .
)
[[ $("$out" --version) == 0.6.0 ]] || { echo 'Unexpected pre-switch version.' >&2; exit 1; }
