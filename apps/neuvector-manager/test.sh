#!/usr/bin/env bash
# Smoke test for a built NeuVector manager image: tools/qw/internal/smoke/neuvectormanager.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke neuvector-manager "$@"
