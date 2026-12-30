#!/usr/bin/env bash
# Smoke test for a built olivetin image: tools/qw/internal/smoke/olivetin.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke olivetin "$@"
