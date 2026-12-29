#!/usr/bin/env bash
# Smoke test for a built dagu image: tools/qw/internal/smoke/dagu.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke dagu "$@"
