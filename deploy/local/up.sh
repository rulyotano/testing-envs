#!/usr/bin/env bash
# Starts the local stack. Safe to run again: it also pushes changes made under examples/.
set -euo pipefail
source "$(dirname "$0")/lib.sh"

# Built first: compiling needs about 1.5 GB, which is free before Kubernetes starts.
echo "== App image"
compose build -q app

echo "== Containers"
mkdir -p "$HERE/.state"
compose up -d gitea runner registry postgres mongo rabbitmq k3s
wait_for 120 "Gitea" curl -fsS http://localhost:3000/api/healthz
wait_for 180 "Kubernetes" kc get --raw /readyz

echo "== Gitea user"
compose exec -T -u git gitea gitea admin user list | grep -qw "$GIT_USER" ||
  compose exec -T -u git gitea gitea admin user create --admin --username "$GIT_USER" \
    --password "$GIT_PASSWORD" --email dev@localhost.local --must-change-password=false

echo "== Example repositories"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
push_repo() { # <source directory> <repository name>
  local work="$TMP/$2"
  if ! lgit clone -q "$GIT_PUSH_URL/$2.git" "$work" 2>/dev/null; then
    lgit init -q -b main "$work"
    lgit -C "$work" remote add origin "$GIT_PUSH_URL/$2.git"
  fi
  # Only adds and overwrites, so environments already in envs/ survive.
  cp -R "$1/." "$work/"
  lgit -C "$work" add -A
  lgit -C "$work" diff --cached --quiet && { echo "  $2: unchanged"; return; }
  lgit -C "$work" commit -qm "Seed from examples/"
  lgit -C "$work" push -q origin HEAD:main 2>&1 | { grep -i error || true; }
  echo "  $2: pushed"
}
push_repo "$EXAMPLES/argo-cd-devops" argo-cd-devops
for dir in "$EXAMPLES"/services/*/; do push_repo "${dir%/}" "$(basename "$dir")"; done

echo "== Argo CD $ARGOCD_VERSION"
kc create namespace argocd --dry-run=client -o yaml | kc apply -f - >/dev/null
kc apply -n argocd --server-side --force-conflicts \
  -f "https://raw.githubusercontent.com/argoproj/argo-cd/$ARGOCD_VERSION/manifests/install.yaml" >/dev/null
# Single sign-on and notifications are not used; stopping them saves memory.
kc scale -n argocd --replicas=0 deployment/argocd-dex-server deployment/argocd-notifications-controller >/dev/null
# The web UI needs no login and is read-only: changes go through Git.
kc patch configmap argocd-rbac-cm -n argocd --type merge -p '{"data":{"policy.default":"role:readonly"}}' >/dev/null
# Poll Git every 30 seconds.
PATCHED="$(kc patch configmap argocd-cm -n argocd --type merge \
  -p '{"data":{"timeout.reconciliation":"30s","timeout.reconciliation.jitter":"0s","users.anonymous.enabled":"true","admin.enabled":"false"}}')"
# Plain HTTP behind the ingress.
PATCHED+="$(kc patch configmap argocd-cmd-params-cm -n argocd --type merge -p '{"data":{"server.insecure":"true"}}')"
# Argo CD reads these only at startup, so restart it when they change.
[[ "$PATCHED" == *"no change"*"no change"* ]] ||
  kc rollout restart -n argocd statefulset/argocd-application-controller deployment/argocd-repo-server \
    deployment/argocd-server >/dev/null
for target in deployment/argocd-repo-server deployment/argocd-applicationset-controller \
  deployment/argocd-redis deployment/argocd-server statefulset/argocd-application-controller; do
  kc rollout status -n argocd "$target" --timeout=300s
done
kc apply -f - <"$HERE/k3s/argocd-ui.yaml"
kc apply -f - <"$EXAMPLES/argo-cd-devops/bootstrap/appproject.yaml"
kc apply -f - <"$EXAMPLES/argo-cd-devops/bootstrap/shared.yaml"
# The admin passwords of the shared servers, for the Jobs that set up each environment's databases.
# Not in Git: taken from the containers, plus a key that derives each environment's passwords.
[[ -s "$HERE/.state/provisioner-key" ]] || head -c 24 /dev/urandom | base64 | tr -d '/+=\n' >"$HERE/.state/provisioner-key"
wait_for 120 "shared databases and broker" compose exec -T rabbitmq rabbitmq-diagnostics -q check_port_connectivity
kc create namespace shared --dry-run=client -o yaml | kc apply -f - >/dev/null
kc create secret generic admin -n shared --dry-run=client -o yaml \
  --from-literal=postgres-password="$(compose exec -T postgres printenv POSTGRES_PASSWORD)" \
  --from-literal=mongo-password="$(compose exec -T mongo printenv MONGO_INITDB_ROOT_PASSWORD)" \
  --from-literal=rabbitmq-password="$(compose exec -T rabbitmq printenv RABBITMQ_DEFAULT_PASS)" \
  --from-literal=key="$(cat "$HERE/.state/provisioner-key")" | kc apply -f - >/dev/null
kc apply -f - <"$EXAMPLES/argo-cd-devops/bootstrap/applicationset.yaml"

echo "== App"
ensure_app_state compose run --rm --no-deps -T app hash
compose up -d app
wait_for 60 "API" curl -fsS http://localhost:8080/api/docs

cat <<MSG

Ready.
  App           http://localhost:8080   (alice, bob or admin; the password is the username)
  API docs      http://localhost:8080/api/docs
  Gitea         http://localhost:3000   ($GIT_USER / $GIT_PASSWORD)
  Argo CD       http://argocd.localhost:8088   (no login, read-only)
  Environments  http://<name>.testings.localhost:8088
  Kubernetes    export KUBECONFIG=$HERE/.state/kubeconfig.yaml
  Smoke test    $HERE/smoke.sh
MSG
