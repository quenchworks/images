#!/usr/bin/env bash
# Smoke test for a built fleetbase-console image: tools/qw/internal/smoke/servers180.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke fleetbase-console "$@"
