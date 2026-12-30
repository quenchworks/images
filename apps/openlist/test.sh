#!/usr/bin/env bash
# Smoke test for a built openlist image: tools/qw/internal/smoke/openlist.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke openlist "$@"
