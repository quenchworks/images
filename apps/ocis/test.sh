#!/usr/bin/env bash
# Smoke test for a built ocis image: tools/qw/internal/smoke/ocis.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke ocis "$@"
