#!/usr/bin/env bash
# Smoke test for a built rauthy image: tools/qw/internal/smoke/rauthy.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke rauthy "$@"
