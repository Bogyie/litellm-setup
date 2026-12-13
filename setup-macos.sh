#!/bin/sh
set -eu
[ "$(uname -s)" = "Darwin" ] || { echo "Run this script on Darwin." >&2; exit 1; }
cd "$(dirname "$0")"
os=darwin
. ./setup-unix.sh
