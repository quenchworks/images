#!/usr/bin/env bash
# Smoke test for a built Dockge image: tools/qw/internal/smoke/servers188.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke dockge "$@"
