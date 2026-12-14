#!/usr/bin/env bash
# Smoke test for a built Element Web image: tools/qw/internal/smoke/elementweb.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke element-web "$@"
