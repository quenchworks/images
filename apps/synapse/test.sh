#!/usr/bin/env bash
# Smoke test for a built synapse image: tools/qw/internal/smoke/servers173.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke synapse "$@"
