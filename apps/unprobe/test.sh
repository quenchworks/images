#!/usr/bin/env bash
# Smoke test for a built unprobe image: tools/qw/internal/smoke/unprobe.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke unprobe "$@"
