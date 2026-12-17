#!/usr/bin/env bash
# Smoke test for a built qwdiff image: tools/qw/internal/smoke/qwdiff.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke qwdiff "$@"
