#!/usr/bin/env bash
# Smoke test for a built cross-seed image: tools/qw/internal/smoke/servers200.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke cross-seed "$@"
