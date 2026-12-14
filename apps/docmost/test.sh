#!/usr/bin/env bash
# Smoke test for a built docmost image: tools/qw/internal/smoke/docmost.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke docmost "$@"
