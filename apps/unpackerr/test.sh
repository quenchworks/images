#!/usr/bin/env bash
# Smoke test for a built Unpackerr image: tools/qw/internal/smoke/servers202.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke unpackerr "$@"
