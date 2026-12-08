#!/usr/bin/env bash
# Smoke test for a built LubeLogger image: tools/qw/internal/smoke/servers186.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke lubelogger "$@"
