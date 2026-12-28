#!/usr/bin/env bash
# Smoke test for a built penpot-frontend image: tools/qw/internal/smoke/penpot.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke penpot-frontend "$@"
