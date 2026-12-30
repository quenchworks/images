#!/usr/bin/env bash
# Smoke test for a built solidtime image: tools/qw/internal/smoke/solidtime.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke solidtime "$@"
