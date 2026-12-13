#!/bin/sh
# Source from the OS-specific entry points after changing to this directory.
set -eu
case "$(uname -m)" in
  arm64|aarch64) arch=arm64 ;;
  x86_64|amd64) arch=amd64 ;;
  *) echo "Supported CPUs: arm64 and amd64" >&2; exit 1 ;;
esac
tag=$(cat VERSION)
name="litellm-setup-$os-$arch"
expected=$(awk -v n="$name" '$2 == n {print $1}' SHA256SUMS)
[ "${#expected}" = 64 ] || { echo "Missing checksum" >&2; exit 1; }
verify() {
  if command -v sha256sum >/dev/null; then
    actual=$(sha256sum "$1")
  else
    actual=$(shasum -a 256 "$1")
  fi
  [ "${actual%% *}" = "$expected" ]
}
umask 077
cache="${XDG_CACHE_HOME:-$HOME/.cache}/litellm-setup/$tag"
mkdir -p "$cache"
target="$cache/$name"
if [ ! -f "$target" ] || ! verify "$target"; then
  temp=$(mktemp "$cache/.download.XXXXXXXX")
  trap 'rm -f "$temp"' EXIT
  curl --proto '=https' --proto-redir '=https' -fsSL --retry 2 \
    "https://github.com/Bogyie/litellm-setup/releases/download/$tag/$name?download=1" -o "$temp"
  verify "$temp" || { echo "SHA-256 mismatch" >&2; exit 1; }
  chmod 700 "$temp"
  mv -f "$temp" "$target"
  trap - EXIT
fi
exec "$target" "$@"
