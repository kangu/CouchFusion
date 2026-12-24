# Shared by build.sh and release.sh, with the working directory at the repo root.
# Build and validate everything in a private directory on the same filesystem.
stage=$(mktemp -d "$PWD/.release.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
go build -mod=readonly -o "$stage/check" ./scripts/release

targets() {
  "$@" linux amd64 linux-x86 couchfusion
  "$@" linux arm64 linux-arm couchfusion
  "$@" darwin amd64 darwin-amd64 couchfusion
  "$@" darwin arm64 darwin-arm64 couchfusion
  "$@" windows amd64 windows couchfusion.exe
}

replace_output() {
  local source=$1 destination=$2 backup
  if [[ -L "$destination" || ( -e "$destination" && ! -d "$destination" ) ]]; then
    echo "Expected a generated directory at $destination" >&2
    return 1
  fi
  # Only replace the previous output after every check of the new one succeeds.
  backup="$stage/previous-$(basename "$source")"
  if [[ -d "$destination" ]]; then mv "$destination" "$backup"; fi
  if ! mv "$source" "$destination"; then
    if [[ -d "$backup" ]]; then mv "$backup" "$destination"; fi
    return 1
  fi
}
