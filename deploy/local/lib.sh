# Shared by up.sh and smoke.sh.
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
EXAMPLES="$HERE/../../examples"
GIT_USER=dev
GIT_PASSWORD=local-dev-only
GIT_HOST_URL="http://localhost:3000/$GIT_USER"
GIT_PUSH_URL="http://$GIT_USER:$GIT_PASSWORD@localhost:3000/$GIT_USER"
REGISTRY=localhost:5001
ARGOCD_VERSION=v3.6.6

compose() { docker compose -f "$HERE/compose.yaml" "$@"; }

# Runs inside the k3s container, so it can never touch another cluster in your kubeconfig.
kc() { compose exec -T k3s kubectl "$@"; }

# Ignore the machine's git identity, signing and credential helpers.
lgit() {
  git -c user.name=seed -c user.email=seed@localhost -c commit.gpgsign=false \
    -c credential.helper= -c core.hooksPath=/dev/null "$@"
}

# wait_for <seconds> <description> <command...>
wait_for() {
  local deadline=$((SECONDS + $1)) what="$2"
  shift 2
  printf '  waiting: %s ' "$what"
  until "$@" >/dev/null 2>&1; do
    if ((SECONDS >= deadline)); then
      echo " TIMED OUT"
      return 1
    fi
    printf '.'
    sleep 3
  done
  echo " ok"
}
