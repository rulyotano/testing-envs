// Run by mongo.sh. ACTION is setup or drop; PLAN lists the services, their database (also the
// user name), password and seed files.
const { execFileSync } = require('child_process');
const { MONGO_ADMIN_PASSWORD, KEY, ...seedEnv } = process.env; // .sh seeds never see these
const { ENV_NAME, MONGO_HOST, ACTION, PLAN } = process.env;
const log = (message) => print(`[${ENV_NAME}] ${message}`);

function connect(url) {
  for (let attempt = 1; ; attempt++) {
    try {
      const conn = new Mongo(url);
      conn.getDB('admin').runCommand({ ping: 1 });
      return conn;
    } catch (err) {
      if (attempt >= 90) throw err;
      sleep(2000);
    }
  }
}

const admin = connect(`mongodb://admin:${encodeURIComponent(MONGO_ADMIN_PASSWORD)}@${MONGO_HOST}:27017/admin`);

if (ACTION === 'setup') {
  for (const s of JSON.parse(PLAN)) {
    const own = admin.getDB(s.db);
    if (own.getUser(s.db)) own.updateUser(s.db, { pwd: s.pwd });
    else own.createUser({ user: s.db, pwd: s.pwd, roles: [{ role: 'dbOwner', db: s.db }] });

    // Seeds run as the service's own user, each once, like migrations: a changed seed needs a new name.
    const url = `mongodb://${s.db}:${s.pwd}@${MONGO_HOST}:27017/${s.db}`;
    const seeded = new Mongo(url).getDB(s.db);
    for (const file of s.seeds) {
      if (seeded.testing_env_seeds.countDocuments({ _id: file }) > 0) continue;
      log(`mongo ${s.db}: seed ${file}`);
      const path = `/seeds/${s.service}/${file}`;
      if (file.endsWith('.js')) {
        db = seeded; // what the seed sees as db
        load(path);
      } else {
        execFileSync('sh', [path], { stdio: 'inherit', env: { ...seedEnv, MONGO_URL: url } });
      }
      seeded.testing_env_seeds.insertOne({ _id: file, ranAt: new Date() });
    }
    log(`mongo ${s.db}: ready`);
  }
} else if (ACTION === 'drop') {
  // A database without data is not listed, but its user still exists, so look in both places.
  const names = new Set(admin.getDB('admin').adminCommand({ listDatabases: 1, nameOnly: true }).databases.map((d) => d.name));
  admin.getDB('admin').system.users.distinct('db').forEach((n) => names.add(n));
  for (const name of names) {
    if (!name.startsWith(`${ENV_NAME}_`)) continue;
    const d = admin.getDB(name);
    d.dropAllUsers();
    d.dropDatabase();
    log(`mongo: drop ${name}`);
  }
} else {
  throw new Error(`unknown ACTION ${ACTION}`);
}
