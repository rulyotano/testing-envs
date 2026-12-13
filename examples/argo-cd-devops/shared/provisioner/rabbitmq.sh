# rabbitmq.sh setup|drop
# setup: a vhost and user named after the environment. drop: removes both.
. /scripts/lib.sh
api() { # method path [curl args]: prints the HTTP status
	method=$1 path=$2
	shift 2
	curl -sS -o /dev/null -w '%{http_code}' -u "admin:$RABBITMQ_ADMIN_PASSWORD" \
		-H 'content-type: application/json' -X "$method" "http://$RABBITMQ_HOST:15672/api$path" "$@"
}
expect() { # codes... -- method path [body]
	want=""
	while [ "$1" != -- ]; do want="$want $1" && shift; done
	shift
	code=$(api "$@")
	case " $want " in *" $code "*) ;; *) echo "rabbitmq: $1 $2 answered $code" >&2 && exit 1 ;; esac
}

tries=0
until [ "$(api GET /overview || true)" = 200 ]; do
	tries=$((tries + 1)) && [ "$tries" -lt 90 ] || { echo "rabbitmq: not reachable" >&2 && exit 1; }
	sleep 2
done

case "$1" in
setup)
	expect 201 204 -- PUT "/vhosts/$ENV_NAME"
	expect 201 204 -- PUT "/users/$ENV_NAME" --data "{\"password\":\"$(password "rabbitmq:$ENV_NAME")\",\"tags\":\"\"}"
	expect 201 204 -- PUT "/permissions/$ENV_NAME/$ENV_NAME" --data '{"configure":".*","write":".*","read":".*"}'
	log "rabbitmq vhost $ENV_NAME: ready"
	;;
drop)
	expect 204 404 -- DELETE "/vhosts/$ENV_NAME"
	expect 204 404 -- DELETE "/users/$ENV_NAME"
	log "rabbitmq: drop vhost $ENV_NAME"
	;;
esac
