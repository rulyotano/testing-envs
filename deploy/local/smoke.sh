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
USERS="$(head_of users)" ORDERS="$(head_of orders)" WEB="$(head_of web)"
wait_for 600 "users:${USERS:0:8}" image_exists users "$USERS"
wait_for 600 "orders:${ORDERS:0:8}" image_exists orders "$ORDERS"
wait_for 600 "web:${WEB:0:8}" image_exists web "$WEB"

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
    host: $NAME-users.testings.localhost
    env:
      ORDER_EVENTS_QUEUE: $NAME.order-created
    rabbitmq: true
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
    host: $NAME-orders.testings.localhost
    env:
      ORDER_EVENTS_QUEUE: $NAME.order-created
    postgres:
      seed:
        01-init.sql: |
$(indent "$EXAMPLES/services/orders/.devops/seed/01-init.sql")
    rabbitmq: true
  - name: web
    branch: main
    commit: "$WEB"
    image: $REGISTRY/web
    port: 8080
    healthPath: /health
    host: $NAME-web.testings.localhost
YAML
push "smoke: create $NAME"
wait_for 420 "environment answers" get /orders

BODY="$(get /orders)"
echo "  $BODY"
grep -q '"user":"Ada"' <<<"$BODY"       # Postgres seed + orders -> users -> Mongo seed
grep -q "\"commit\":\"$ORDERS\"" <<<"$BODY"
# Each service on its own host, from /
for svc in users orders; do
  curl -fsS -m 15 "http://$NAME-$svc.testings.localhost:8088/" | grep -q "\"service\":\"$svc\""
  echo "  http://$NAME-$svc.testings.localhost:8088/ is $svc"
done
curl -fsS -m 15 "http://$NAME-users.testings.localhost:8088/users" | grep -q '"Ada"'
# The frontend: its page, and the API calls it forwards to orders and users
WEB_URL="http://$NAME-web.testings.localhost:8088"
curl -fsS -m 15 "$WEB_URL/" | grep -q "<title>Demo shop</title>"
curl -fsS -m 15 "$WEB_URL/api/orders" | grep -q '"user":"Ada"'
curl -fsS -m 15 "$WEB_URL/api/users" | grep -q '"name":"Ada"'
echo "  $WEB_URL/ serves the page and forwards /api/orders and /api/users"

# RabbitMQ: a new order in orders reaches users as an event
ITEM="smoke-$RANDOM"
curl -fsS -m 15 -H 'Content-Type: application/json' -d "{\"item\":\"$ITEM\",\"userId\":1}" \
  "http://$NAME-orders.testings.localhost:8088/orders" >/dev/null
event_arrived() { curl -fsS -m 5 "http://$NAME-users.testings.localhost:8088/users/events" | grep -q "\"item\":\"$ITEM\""; }
wait_for 60 "order.created reaches users" event_arrived
healthy() { [[ "$(kc get application -n argocd "env-$NAME" -o jsonpath='{.status.sync.status}/{.status.health.status}')" == Synced/Healthy ]]; }
wait_for 120 "Argo CD reports Synced/Healthy" healthy
echo "  images: $(kc get application -n argocd "env-$NAME" -o jsonpath='{.status.summary.images}')"

echo "== Delete $NAME"
rm "$REPO/$FILE"
push "smoke: delete $NAME"
wait_for 240 "Application and namespace gone" gone

echo "SMOKE TEST PASSED"
