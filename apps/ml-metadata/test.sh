#!/usr/bin/env bash
# Smoke test for a built Kavita image: tools/qw/internal/smoke/ml_metadata.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke ml-metadata "$@"
