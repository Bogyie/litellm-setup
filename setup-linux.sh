#!/bin/sh
set -eu
[ "$(uname -s)" = "Linux" ] || { echo "Run this script on Linux." >&2; exit 1; }
cd "$(dirname "$0")"
os=linux
. ./setup-unix.sh
