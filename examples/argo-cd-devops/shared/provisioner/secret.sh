# secret.sh: writes the URLs of the environment's databases and broker to the Secret "backing" in
# its namespace, where its Deployments read them. Keys: <service>-postgres-url,
# <service>-mongo-url and rabbitmq-url.
. /scripts/lib.sh
data=""
add() { data="$data${data:+,}\"$1\":\"$(printf '%s' "$2" | base64 | tr -d '\n')\""; }

for s in ${POSTGRES_SERVICES:-}; do
	db=$(dbname "$s")
	add "$s-postgres-url" "postgres://$db:$(password "$db")@$POSTGRES_HOST:5432/$db?sslmode=disable"
done
for s in ${MONGO_SERVICES:-}; do
	db=$(dbname "$s")
	add "$s-mongo-url" "mongodb://$db:$(password "$db")@$MONGO_HOST:27017/$db"
done
if [ -n "${RABBITMQ:-}" ]; then
	add rabbitmq-url "amqp://$ENV_NAME:$(password "rabbitmq:$ENV_NAME")@$RABBITMQ_HOST:5672/$ENV_NAME"
fi

ns="env-$ENV_NAME"
sa=/var/run/secrets/kubernetes.io/serviceaccount
# Server-side apply: creates the Secret, or replaces its keys with these.
curl -fsS -o /dev/null --cacert "$sa/ca.crt" -H "Authorization: Bearer $(cat "$sa/token")" \
	-H 'Content-Type: application/apply-patch+yaml' -X PATCH \
	--data-binary "{\"apiVersion\":\"v1\",\"kind\":\"Secret\",\"metadata\":{\"name\":\"backing\",\"namespace\":\"$ns\"},\"data\":{$data}}" \
	"https://kubernetes.default.svc/api/v1/namespaces/$ns/secrets/backing?fieldManager=testing-env-provisioner&force=true"
log "secret $ns/backing: written"
