# Sourced by the other scripts. Needs ENV_NAME and KEY.
set -eu

case "${ENV_NAME:-}" in '' | *[!a-z0-9]*) echo "invalid ENV_NAME" >&2 && exit 1 ;; esac

log() { echo "[$ENV_NAME] $*"; }

# POSTGRES_SERVICES and MONGO_SERVICES list the services that use each server.
for s in ${POSTGRES_SERVICES:-} ${MONGO_SERVICES:-}; do
	case "$s" in *[!a-z0-9-]*) echo "invalid service name $s" >&2 && exit 1 ;; esac
done

# The database of a service, which is also its user: <env>_<service>, with - as _.
# Environment names have no _, so the prefix "<env>_" belongs to one environment only.
dbname() { printf '%s_%s' "$ENV_NAME" "$1" | tr - _; }

# A password derived from KEY, so every step computes the same one without storing it.
password() { printf '%s:%s' "$KEY" "$1" | sha256sum | cut -c1-32; }

# The seed files of a service, in order. The API allows only [A-Za-z0-9_.-] in their names,
# which keeps them safe to put in quotes below; anything else is skipped.
seeds() {
	[ -d "/seeds/$1" ] || return 0
	ls "/seeds/$1" | sort | grep -E '^[A-Za-z0-9][A-Za-z0-9_.-]*$' || true
}
