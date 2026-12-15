#!/usr/bin/env bash
# Smoke test for a built wekan image: tools/qw/internal/smoke/wekan.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke wekan "$@"
