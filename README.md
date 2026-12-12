# Testing Environments

This project is a framework to create dynamic testing environments that helps boost a company's development, testing and deployment process. It uses Docker and Kubernetes as pillars, which are standard in modern software engineering companies. It is currently a work in progress.

- [ARCHITECTURE.md](ARCHITECTURE.md): how it works, and why
- [docs/add-a-service.md](docs/add-a-service.md): tutorial, add your own service to an environment
- [docs/implementation-plan.md](docs/implementation-plan.md): what is built and what is next

## Run it locally

The local stack runs a Git server with CI (Gitea), an image registry, and Kubernetes with Argo CD. It deploys two example services from `examples/`.

### Requirements

- Docker with Compose, Git and curl, on macOS or Linux.
- About 4 GB of memory for Docker, with nothing else running in it.
- These ports free on `localhost`: 3000, 5001, 6550, 8088.

With Rancher Desktop, turn off its built-in Kubernetes. The stack brings its own, and 4 GB is not enough for both:

```bash
rdctl set --kubernetes.enabled=false   # stops anything running in it; use =true to bring it back
```

### Commands

| To | Run |
|---|---|
| Start, or push changes made under `examples/` | `deploy/local/up.sh` |
| Test everything end to end | `deploy/local/smoke.sh` |
| Stop, keeping data | `docker compose -f deploy/local/compose.yaml stop` |
| Delete everything, including data | `docker compose -f deploy/local/compose.yaml down -v` |
| See environments | Open http://argocd.localhost:8088, or `docker compose -f deploy/local/compose.yaml exec k3s kubectl get applications -n argocd` |
| Get into K8s cluster | `docker compose -f deploy/local/compose.yaml exec -it k3s sh` |

### API

With the stack running (this also needs Go):

```bash
deploy/local/api.sh   # http://localhost:8080; Ctrl+C to stop
```

The users are `alice`, `bob` and `admin`; each password is the same as the username. In another terminal:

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

### Web app

With the API running (this also needs Node.js 20 or later), in another terminal:

```bash
cd web
npm install   # first time only
npm run dev   # http://localhost:5173
```

Sign in with the same users. The dev server forwards `/api` to `localhost:8080`; set `API_URL` to point it elsewhere. The "open in Argo CD" link on the details page comes from `VITE_ARGOCD_URL` in `web/.env.development`.

What each user can do:

- **Everyone:** see all environments, and filter to their own; create up to 3.
- **The owner:** redeploy, edit (change services or branches) and delete their environments. Redeploy and edit also extend it by 7 days.
- **Admin:** all of that on anyone's environment, plus the **Services** page to add, change and remove services in the catalog.

### Addresses

| What | Where |
|---|---|
| Web app | http://localhost:5173 |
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
