#!/usr/bin/env bash
# Smoke test for a built apicurio-registry image: tools/qw/internal/smoke/apicurio_registry.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke apicurio-registry "$@"
