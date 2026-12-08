#!/usr/bin/env bash
# Smoke test for a built Appsmith image: tools/qw/internal/smoke/servers177.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke appsmith "$@"
