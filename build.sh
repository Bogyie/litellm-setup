#!/bin/sh
set -eu
cd "$(dirname "$0")"
tag=$(cat VERSION)
mkdir -p dist
export CGO_ENABLED=0
for os in darwin linux windows; do
  for arch in amd64 arm64; do
    file="litellm-setup-$os-$arch"
    if [ "$os" = windows ]; then file="$file.exe"; fi
    echo "Building $file"
    GOOS=$os GOARCH=$arch go build -mod=readonly -trimpath -buildvcs=false \
      -ldflags "-s -w -X main.version=$tag" -o "dist/$file" .
  done
done
(
  cd dist
  if command -v sha256sum >/dev/null; then
    sha256sum litellm-setup-* > SHA256SUMS
  else
    shasum -a 256 litellm-setup-* > SHA256SUMS
  fi
)
