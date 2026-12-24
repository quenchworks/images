#!/usr/bin/env bash
# Smoke test for a built Rundeck image: tools/qw/internal/smoke/rundeck.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke rundeck "$@"
