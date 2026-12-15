#!/usr/bin/env bash
set -euo pipefail

guard=.github/scripts/check-release-plan.jq
plan='{"resource_changes":[{"address":"google_cloud_run_v2_service.web[0]","change":{"actions":["update"],"before":{"template":[{"containers":[{"image":"old","env":[{"name":"X","value":"one"}]}]}]},"after":{"template":[{"containers":[{"image":"new","env":[{"name":"X","value":"one"}]}]}]},"after_unknown":{}}}],"output_changes":{}}'

printf '%s' "$plan" | jq -e -f "$guard" > /dev/null
for mutation in \
  '.resource_changes[0].change.after.template[0].containers[0].env[0].value = "two"' \
  '.resource_changes[0].change.after_unknown.template = [{"containers":[{"env":true}]}]' \
  '.resource_changes += [{"address":"other","change":{"actions":["delete"]}}]' \
  '.output_changes.example.actions = ["update"]'; do
  if printf '%s' "$plan" | jq "$mutation" | jq -e -f "$guard" > /dev/null; then
    printf 'Release guard accepted an unsafe plan: %s\n' "$mutation" >&2
    exit 1
  fi
done