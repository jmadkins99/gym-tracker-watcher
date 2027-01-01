#!/usr/bin/env bash
# usage: test-rules.sh
# Tests the recording rules with known numbers. It needs Docker, and uses the
# Prometheus image the cluster runs, which also holds the rule tester.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

image=$(sed -n 's/^ *image: \(prom\/prometheus:.*\)$/\1/p' k8s/prometheus.yaml)
docker run --rm --entrypoint promtool --volume "$PWD/prometheus:/rules:ro" "$image" test rules /rules/rules_test.yml
