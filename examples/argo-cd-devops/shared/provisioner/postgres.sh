# postgres.sh setup|drop
# setup: a database and user per service in POSTGRES_SERVICES, then its seeds from /seeds/<service>.
# drop: every database and user of the environment.
. /scripts/lib.sh
export PGHOST="$POSTGRES_HOST" PGUSER=postgres PGPASSWORD="$POSTGRES_ADMIN_PASSWORD"
q() { psql -v ON_ERROR_STOP=1 -qtAX "$@"; }

until pg_isready -q; do sleep 2; done

setup() {
	db=$(dbname "$1")
	pass=$(password "$db")
	q -d postgres <<SQL
SELECT format('CREATE ROLE %I LOGIN', '$db') WHERE NOT EXISTS (SELECT FROM pg_roles WHERE rolname = '$db')\gexec
ALTER ROLE "$db" PASSWORD '$pass';
SELECT format('CREATE DATABASE %I OWNER %I', '$db', '$db') WHERE NOT EXISTS (SELECT FROM pg_database WHERE datname = '$db')\gexec
REVOKE ALL ON DATABASE "$db" FROM PUBLIC;
SQL
	# Seeds run as the service's own user, each once, like migrations: a changed seed needs a new name.
	(
		export PGUSER="$db" PGPASSWORD="$pass" PGDATABASE="$db"
		export POSTGRES_USER="$db" POSTGRES_PASSWORD="$pass" POSTGRES_DB="$db" # for .sh seeds
		q -c 'CREATE TABLE IF NOT EXISTS testing_env_seeds (name text PRIMARY KEY, ran_at timestamptz NOT NULL DEFAULT now())'
		for f in $(seeds "$1"); do
			[ -z "$(q -c "SELECT 1 FROM testing_env_seeds WHERE name = '$f'")" ] || continue
			log "postgres $db: seed $f"
			case "$f" in
			*.sql) q --single-transaction -f "/seeds/$1/$f" ;;
			*.sh) env -u POSTGRES_ADMIN_PASSWORD -u KEY sh "/seeds/$1/$f" ;; # seeds never see these
			esac
			q -c "INSERT INTO testing_env_seeds (name) VALUES ('$f')"
		done
	)
	log "postgres $db: ready"
}

drop() {
	for db in $(q -d postgres -c "SELECT datname FROM pg_database WHERE datname LIKE '${ENV_NAME}\_%'"); do
		log "postgres: drop $db"
		q -d postgres -c "DROP DATABASE IF EXISTS \"$db\" WITH (FORCE)"
	done
	for role in $(q -d postgres -c "SELECT rolname FROM pg_roles WHERE rolname LIKE '${ENV_NAME}\_%'"); do
		q -d postgres -c "DROP ROLE IF EXISTS \"$role\""
	done
}

case "$1" in
setup) for s in ${POSTGRES_SERVICES:-}; do setup "$s"; done ;;
drop) drop ;;
esac
