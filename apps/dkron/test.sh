#!/usr/bin/env bash
# Smoke test for a built dkron image: tools/qw/internal/smoke/dkron.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke dkron "$@"
