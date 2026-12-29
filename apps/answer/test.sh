#!/usr/bin/env bash
# Smoke test for a built answer image: tools/qw/internal/smoke/answer.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke answer "$@"
