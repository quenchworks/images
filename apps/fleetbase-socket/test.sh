#!/usr/bin/env bash
# Smoke test for a built fleetbase-socket image: tools/qw/internal/smoke/servers178.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke fleetbase-socket "$@"
