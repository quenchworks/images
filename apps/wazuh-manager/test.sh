#!/usr/bin/env bash
# Smoke test for a built Wazuh manager image: tools/qw/internal/smoke/wazuh_manager.go. Usage: test.sh <image-ref> [version]
exec go -C "$(cd "$(dirname "$0")/../../tools/qw" && pwd)" run . smoke wazuh-manager "$@"
