#!/usr/bin/env bash
# Smoke test for a built Arcane image: tools/qw/internal/smoke/servers182.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke arcane "$@"
