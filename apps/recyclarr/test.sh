#!/usr/bin/env bash
# Smoke test for a built Recyclarr image: tools/qw/internal/smoke/servers204.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke recyclarr "$@"
