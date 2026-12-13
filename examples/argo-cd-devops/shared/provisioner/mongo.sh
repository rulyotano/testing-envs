# mongo.sh setup|drop
# setup: a database and user per service in MONGO_SERVICES, then its seeds from /seeds/<service>.
# drop: every database and user of the environment.
# One mongosh process does it all (see mongo.js): each one takes about 150 MB and seconds of CPU
# to start, which adds up when several environments deploy at once.
. /scripts/lib.sh
plan=""
for s in ${MONGO_SERVICES:-}; do
	db=$(dbname "$s")
	files=""
	for f in $(seeds "$s"); do files="$files${files:+,}\"$f\""; done
	plan="$plan${plan:+,}{\"service\":\"$s\",\"db\":\"$db\",\"pwd\":\"$(password "$db")\",\"seeds\":[$files]}"
done
ACTION="$1" PLAN="[$plan]" exec mongosh --quiet --norc --nodb /scripts/mongo.js
