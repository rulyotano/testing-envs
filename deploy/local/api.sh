#!/usr/bin/env bash
# Runs the API from source on http://localhost:8080 against the local stack, for working on it.
# up.sh already runs the same API in a container; this stops that one first.
# Users: alice, bob and admin. Each password is the same as the username.
set -euo pipefail
source "$(dirname "$0")/lib.sh"
cd "$HERE/../.."
STATE="$HERE/.state"

if [[ -n "$(compose ps -q --status running app 2>/dev/null)" ]]; then
  echo "Stopping the app container, which uses port 8080 (up.sh starts it again)."
  compose stop app >/dev/null
fi
ensure_app_state go run ./cmd/api hash

export BASE_DOMAIN=testings.localhost BASE_PORT=8088
export GITOPS_REPO="$GIT_HOST_URL/argo-cd-devops.git" GIT_USERNAME="$GIT_USER" GIT_TOKEN="$GIT_PASSWORD"
export JWT_SECRET_FILE="$STATE/jwt-secret" USERS_FILE="$STATE/users.yaml"
# Only ever the local cluster, never the one your own kubeconfig points at.
export KUBECONFIG="$STATE/kubeconfig.yaml" KUBE_CONTEXT=default
export EXPIRY_INTERVAL="${EXPIRY_INTERVAL:-1m}"
exec go run ./cmd/api
