#!/usr/bin/env bash
# Smoke test for a built opencloud image: tools/qw/internal/smoke/opencloud.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke opencloud "$@"
