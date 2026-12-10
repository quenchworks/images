#!/usr/bin/env bash
# Smoke test for a built Tautulli image: tools/qw/internal/smoke/servers197.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke tautulli "$@"
