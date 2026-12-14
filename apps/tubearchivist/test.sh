#!/usr/bin/env bash
# Smoke test for a built TubeArchivist image: tools/qw/internal/smoke/servers208.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke tubearchivist "$@"
