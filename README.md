# Testing Environments

This project is a framework to create dynamic testing environments that helps boost a company's development, testing and deployment process. It uses Docker and Kubernetes as pillars, which are standard in modern software engineering companies. It is currently a work in progress.

- [ARCHITECTURE.md](ARCHITECTURE.md): how it works, and why
- [docs/add-a-service.md](docs/add-a-service.md): tutorial, add your own service to an environment
- [docs/implementation-plan.md](docs/implementation-plan.md): what is built and what is next

## Run it locally

The local stack runs the app, a Git server with CI (Gitea), an image registry, and Kubernetes with Argo CD. It deploys example services from `examples/`:

| Service | What it shows |
|---|---|
| `users` | Go API with MongoDB and a seed; consumes `order.created` events and lists them at `/users/events` |
| `orders` | Go API with Postgres and a call to `users`; `POST /orders` publishes `order.created` to RabbitMQ, on the queue `<env>.order-created` |
| `web` | A frontend: nginx serves a page and forwards `/api/orders` and `/api/users` to the services, so the page needs no per-environment build and no CORS. Place an order there and watch the event arrive in `users` |

Create an environment with all three and open the `web` URL from its details page.

Their databases and queues live on one PostgreSQL, one MongoDB and one RabbitMQ, run by Docker Compose next to Kubernetes; each environment gets its own databases, vhost and users there, created when it deploys and dropped when it is deleted.

### Requirements

- Docker with Compose, Git and curl, on macOS or Linux.
- About 6 GB of memory for Docker, with nothing else running in it. That holds the stack and about 8 environments.
- These ports free on `localhost`: 3000, 5001, 6550, 8080, 8088.

Nothing else is needed: the app is built inside Docker. Go and Node.js are only for working on the code.

With Rancher Desktop, turn off its built-in Kubernetes. The stack brings its own, and the memory is not enough for both:

```bash
rdctl set --kubernetes.enabled=false   # stops anything running in it; use =true to bring it back
```

### Commands

| To | Run |
|---|---|
| Start (about 5 minutes the first time), or rebuild the app and push changes made under `examples/` | `deploy/local/up.sh` |
| Test everything end to end | `deploy/local/smoke.sh` |
| Stop, keeping data | `docker compose -f deploy/local/compose.yaml stop` |
| Delete everything, including data | `docker compose -f deploy/local/compose.yaml down -v` |
| See environments | Open http://argocd.localhost:8088, or `docker compose -f deploy/local/compose.yaml exec k3s kubectl get applications -n argocd` |
| Get into K8s cluster | `docker compose -f deploy/local/compose.yaml exec -it k3s sh` |

### Use it

Open **http://localhost:8080** and sign in as `alice`, `bob` or `admin`; each password is the same as the username.

- **Everyone:** see all environments, and filter to their own; create up to 3.
- **The owner:** redeploy, edit (change services or branches) and delete their environments. Redeploy and edit also extend it by 7 days.
- **Admin:** all of that on anyone's environment, plus the **Services** page to add, change and remove services in the catalog.

Each environment is at `http://<name>.testings.localhost:8088`. Each service also has its own address, `http://<name>-<service>.testings.localhost:8088`, serving from `/`; the details page links it.

To add your own service, follow [docs/add-a-service.md](docs/add-a-service.md).

### API

The same address serves the API. For example:

```bash
TOKEN=$(curl -s localhost:8080/api/login -d '{"username":"alice","password":"alice"}' | sed 's/.*"token":"\([^"]*\)".*/\1/')

# Create; it is ready in about a minute
curl -H "Authorization: Bearer $TOKEN" localhost:8080/api/environments \
  -d '{"name":"demo","services":[{"name":"users","branch":"main"},{"name":"orders","branch":"main"}]}'
curl http://demo.testings.localhost:8088/orders

# Delete
curl -X DELETE -H "Authorization: Bearer $TOKEN" localhost:8080/api/environments/demo
```

#### API reference

With the API running, open **http://localhost:8080/api/docs** (Swagger UI; no login needed to read it). To try requests there: call `POST /login`, copy the token, click **Authorize** and paste it. The same description is in [`internal/presentation/openapi.yaml`](internal/presentation/openapi.yaml).

Each environment has a `status`, calculated on every read: `Pending` → `Deploying` (or `WaitingForImage` while CI builds) → `Ready`, and `Deleting` after a delete. `Failed` and `Unknown` (the cluster cannot be reached) can also appear. Each service has its own status, with a `message` such as `CrashLoopBackOff`.

To redeploy new commits, or extend an environment by 7 days, send its services again with `PUT /api/environments/{name}`. The API deletes environments when they expire; locally it checks every minute.

Run the tests with `go test ./...`; they do not need the stack.

### Working on the code

`up.sh` runs the app from the `Dockerfile`. To change it with fast reloads, run it from source instead (needs Go and Node.js 20 or later):

```bash
deploy/local/api.sh   # the API on :8080; stops the app container first. Ctrl+C to stop
cd web && npm install && npm run dev   # the web app on http://localhost:5173, forwarding /api to :8080
```

`up.sh` starts the container again. The "open in Argo CD" link comes from `VITE_ARGOCD_URL` (`web/.env.development`, or a build argument in `deploy/local/compose.yaml`).

### Addresses

| What | Where |
|---|---|
| App | http://localhost:8080 |
| API | http://localhost:8080/api |
| Gitea | http://localhost:3000 (user `dev`, password `local-dev-only`) |
| Argo CD | http://argocd.localhost:8088 (no login, read-only) |
| API docs | http://localhost:8080/api/docs |
| An environment | `http://<name>.testings.localhost:8088` |
| Image registry | `localhost:5001` |
| Kubernetes | `export KUBECONFIG=$PWD/deploy/local/.state/kubeconfig.yaml` |

In Safari, `*.localhost` addresses may not work; use Chrome or Firefox.

### Troubleshooting

- **Timeouts, or everything is very slow:** Docker is out of memory. Delete unused environments or give Docker more.
- **The smoke test waits for an image and times out:** the build failed. See the repository's Actions tab in Gitea.
- **An environment does not come up:** `docker compose -f deploy/local/compose.yaml exec k3s kubectl get pods -n env-<name>`

> **Warning:** the CI runner can control your Docker. Only run code you trust in it.
