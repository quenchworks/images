#!/usr/bin/env bash
# Smoke test for a built pypiserver image: tools/qw/internal/smoke/pypiserver.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke pypiserver "$@"
