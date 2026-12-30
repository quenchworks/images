#!/usr/bin/env bash
# Smoke test for a built diun image: tools/qw/internal/smoke/diun.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke diun "$@"
