#!/usr/bin/env bash
# End-to-end check of the GitOps half: one file in Git creates, and then deletes, an environment.
set -euo pipefail
source "$(dirname "$0")/lib.sh"

NAME="smoke$RANDOM"
TMP="$(mktemp -d)"
REPO="$TMP/repo"
FILE="envs/$NAME.yaml"

head_of() { lgit ls-remote "$GIT_HOST_URL/$1.git" refs/heads/main | cut -f1; }
image_exists() {
  curl -fsS -o /dev/null -H 'Accept: application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json, application/vnd.docker.distribution.manifest.list.v2+json' \
    "http://$REGISTRY/v2/$1/manifests/$2"
}
push() {
  lgit -C "$REPO" add -A && lgit -C "$REPO" commit -qm "$1" &&
    lgit -C "$REPO" pull -q --rebase && lgit -C "$REPO" push -q
}
get() { curl -fsS -m 15 "http://$NAME.testings.localhost:8088$1"; }
gone() { ! kc get namespace "env-$NAME" && ! kc get application -n argocd "env-$NAME"; }
cleanup() {
  local status=$?
  if ((status != 0)); then
    echo "FAILED. Current state:"
    kc get application -n argocd "env-$NAME" 2>/dev/null || true
    kc get pods -n "env-$NAME" 2>/dev/null || true
    echo "GET /orders:"
    curl -sS -m 15 "http://$NAME.testings.localhost:8088/orders" || true
    echo
  fi
  if [[ -f "$REPO/$FILE" ]]; then
    rm "$REPO/$FILE"
    push "smoke: clean up $NAME" || echo "Could not remove $FILE"
  fi
  rm -rf "$TMP"
}
trap cleanup EXIT

echo "== Images built by CI"
USERS="$(head_of users)" ORDERS="$(head_of orders)"
wait_for 600 "users:${USERS:0:8}" image_exists users "$USERS"
wait_for 600 "orders:${ORDERS:0:8}" image_exists orders "$ORDERS"

echo "== Create $NAME"
lgit clone -q "$GIT_PUSH_URL/argo-cd-devops.git" "$REPO"
mkdir -p "$REPO/envs"
indent() { sed 's/^/          /' "$1"; }
cat >"$REPO/$FILE" <<YAML
name: $NAME
owner: smoke
host: $NAME.testings.localhost
createdAt: "2026-01-01T00:00:00Z"
expiresAt: "2099-01-01T00:00:00Z" # far ahead, or the API's expiry deletes it at once
services:
  - name: users
    branch: main
    commit: "$USERS"
    image: $REGISTRY/users
    port: 8080
    healthPath: /health
    route: /users
    mongo:
      seed:
        01-init.js: |
$(indent "$EXAMPLES/services/users/.devops/seed/01-init.js")
  - name: orders
    branch: main
    commit: "$ORDERS"
    image: $REGISTRY/orders
    port: 8080
    healthPath: /health
    route: /orders
    postgres:
      seed:
        01-init.sql: |
$(indent "$EXAMPLES/services/orders/.devops/seed/01-init.sql")
    rabbitmq: true
YAML
push "smoke: create $NAME"
wait_for 420 "environment answers" get /orders

BODY="$(get /orders)"
echo "  $BODY"
grep -q '"user":"Ada"' <<<"$BODY"       # Postgres seed + orders -> users -> Mongo seed
grep -q '"rabbitmq":"ok"' <<<"$BODY"
grep -q "\"commit\":\"$ORDERS\"" <<<"$BODY"
healthy() { [[ "$(kc get application -n argocd "env-$NAME" -o jsonpath='{.status.sync.status}/{.status.health.status}')" == Synced/Healthy ]]; }
wait_for 120 "Argo CD reports Synced/Healthy" healthy
echo "  images: $(kc get application -n argocd "env-$NAME" -o jsonpath='{.status.summary.images}')"

echo "== Delete $NAME"
rm "$REPO/$FILE"
push "smoke: delete $NAME"
wait_for 240 "Application and namespace gone" gone

echo "SMOKE TEST PASSED"
