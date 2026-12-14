#!/usr/bin/env bash
# Smoke test for a built immich-server image: tools/qw/internal/smoke/immich.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke immich-server "$@"
