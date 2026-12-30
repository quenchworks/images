#!/usr/bin/env bash
# Smoke test for a built coturn image: tools/qw/internal/smoke/coturn.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke coturn "$@"
