#!/usr/bin/env bash
# Smoke test for a built marimo image: tools/qw/internal/smoke/marimo.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke marimo "$@"
