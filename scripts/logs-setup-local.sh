#!/usr/bin/env bash
# Phase 2 of docs/LOGS_MCP_SETUP.md, local-laptop variant: retention (ILM)
# + index template, applied to the loopback Elasticsearch started by
# docker-compose.logs.yml. MUST run before Vector ships its first
# document — a dynamic mapping on the first-ever doc wins the field types
# permanently for that index pattern, and the fix is a reindex, not an
# edit.
#
# This script does not start anything (docker-compose.logs.yml is the
# operator's own `docker compose ... up`); it only talks to an
# already-running ES on 127.0.0.1:9200.
#
# Retention: 7 days, shorter than the Hetzner plan's 15. Reasoning —
# this store exists to rehearse the Hetzner setup and to debug whatever
# the operator is actively working on today; local code (and the shape of
# its logs) changes every session, so log data from last week has little
# of the enduring value production logs have, and there is no production
# traffic volume to retain even if it did. A laptop's disk is also not a
# shared box's disk (no checkoutmate co-tenant to protect, DECISIONS
# ADR-049), so the 7d figure is chosen for data relevance, not disk
# panic — change it freely if a debugging session needs longer-lived data,
# there is no multi-tenant reason to keep it short here.
#
# Usage:
#   ES_PASS=<elastic bootstrap password> ./scripts/logs-setup-local.sh
set -euo pipefail

ES_URL="${ES_URL:-http://127.0.0.1:9200}"
: "${ES_PASS:?set ES_PASS to the 'elastic' user's bootstrap password}"

echo "== ILM policy: delete at 7 days =="
curl -sS -u "elastic:${ES_PASS}" -XPUT "${ES_URL}/_ilm/policy/logs-ledgerguard-local" \
  -H 'content-type: application/json' -d '{
    "policy": {
      "phases": {
        "hot":    {"actions": {"rollover": {"max_age": "1d", "max_primary_shard_size": "5gb"}}},
        "delete": {"min_age": "7d", "actions": {"delete": {}}}
      }
    }
  }'
echo

echo "== Index template: typed core fields =="
curl -sS -u "elastic:${ES_PASS}" -XPUT "${ES_URL}/_index_template/logs-ledgerguard-local" \
  -H 'content-type: application/json' -d '{
    "index_patterns": ["logs-ledgerguard-*"],
    "template": {
      "settings": {
        "number_of_replicas": 0,
        "index.lifecycle.name": "logs-ledgerguard-local"
      },
      "mappings": {
        "properties": {
          "@timestamp":    {"type": "date"},
          "log.level":     {"type": "keyword"},
          "service.name":  {"type": "keyword"},
          "request_id":    {"type": "keyword"},
          "org_id":        {"type": "keyword"},
          "user_id":       {"type": "keyword"},
          "app_id":        {"type": "keyword"},
          "job_id":        {"type": "keyword"},
          "message":       {"type": "text"}
        }
      }
    }
  }'
echo

echo "== Verify =="
curl -sS -u "elastic:${ES_PASS}" "${ES_URL}/_index_template/logs-ledgerguard-local"
echo
echo "Done. Start Vector (docker-compose.logs.yml) only after this returns the template above."
