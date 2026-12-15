#!/usr/bin/env bash
# Smoke test for a built unoom image: tools/qw/internal/smoke/unoom.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke unoom "$@"
