#!/usr/bin/env bash
# Runs the API on http://localhost:8080 against the local stack.
# Users: alice, bob and admin. Each password is the same as the username.
set -euo pipefail
source "$(dirname "$0")/lib.sh"
cd "$HERE/../.."
STATE="$HERE/.state"
mkdir -p "$STATE"
umask 077

if [[ ! -s "$STATE/users.yaml" ]]; then
  {
    echo "users:"
    for user in alice bob admin; do
      role=user
      if [[ $user == admin ]]; then role=admin; fi
      echo "  - {username: $user, role: $role, passwordHash: '$(echo "$user" | go run ./cmd/api hash)'}"
    done
  } >"$STATE/users.yaml.tmp"
  mv "$STATE/users.yaml.tmp" "$STATE/users.yaml"
fi
[[ -s "$STATE/jwt-secret" ]] || openssl rand -hex 32 >"$STATE/jwt-secret"

export BASE_DOMAIN=testings.localhost BASE_PORT=8088
export GITOPS_REPO="$GIT_HOST_URL/argo-cd-devops.git" GIT_USERNAME="$GIT_USER" GIT_TOKEN="$GIT_PASSWORD"
JWT_SECRET="$(cat "$STATE/jwt-secret")"
export JWT_SECRET USERS_FILE="$STATE/users.yaml"
# Only ever the local cluster, never the one your own kubeconfig points at.
export KUBECONFIG="$STATE/kubeconfig.yaml" KUBE_CONTEXT=default
export EXPIRY_INTERVAL="${EXPIRY_INTERVAL:-1m}"
exec go run ./cmd/api
