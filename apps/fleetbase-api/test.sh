#!/usr/bin/env bash
# Smoke test for a built fleetbase-api image: tools/qw/internal/smoke/servers179.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke fleetbase-api "$@"
