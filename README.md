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

Everything is JSON under `/api`. All routes except login need the header `Authorization: Bearer <token>`; a token lasts 8 hours.

| Route | Who | Request body | Success |
|---|---|---|---|
| `POST /api/login` | Anyone | `{"username", "password"}` | 200 `{"token"}` |
| `GET /api/me` | Any user | | 200 `{"username", "role"}` |
| `GET /api/environments` | Any user | | 200, list; add `?owner=me` or `?owner=<username>` to filter |
| `POST /api/environments` | Any user | `{"name", "services": [{"name", "branch"}]}` | 201, the environment |
| `GET /api/environments/{name}` | Any user | | 200, the environment |
| `DELETE /api/environments/{name}` | Owner or admin | | 202, no body |

Environment names are 3 to 30 lowercase letters and digits, starting with a letter. Each user may have 3 environments.

An environment looks like this:

```json
{
  "name": "demo",
  "owner": "alice",
  "url": "http://demo.testings.localhost:8088",
  "createdAt": "2026-01-10T09:00:00Z",
  "expiresAt": "2026-01-17T09:00:00Z",
  "services": [
    { "name": "orders", "branch": "main", "commit": "0ecdd51ab842a24551e59fc5f71c1347efffcafd" }
  ]
}
```

Nothing deletes an environment at `expiresAt` yet.

Errors look like `{"error": "readable message", "code": "ENV_NOT_FOUND"}`:

| Status | Code | Meaning |
|---|---|---|
| 400 | `INVALID_INPUT` | Malformed body, or a name that is not allowed |
| 401 | `UNAUTHENTICATED` | Wrong password, or a missing, invalid or expired token |
| 403 | `FORBIDDEN` | Not the owner or an admin |
| 404 | `ENV_NOT_FOUND`, `SERVICE_NOT_FOUND` | No such environment, or no such service in the catalog |
| 409 | `ENV_EXISTS` | The name is taken |
| 409 | `ENV_LIMIT_REACHED` | You already have 3 environments |
| 409 | `CONFLICT` | Someone else changed the GitOps repository; try again |
| 422 | `BRANCH_NOT_FOUND` | The service has no such branch |
| 422 | `INVALID_SERVICE_CONFIG` | The service's `.devops/testing-env.yaml` is missing or wrong |
| 422 | `MISSING_DEPENDENCY` | A selected service needs one that is not selected |
| 422 | `ROUTE_CONFLICT` | Two services use the same route |
| 500 | `INTERNAL` | Unexpected; see the API's log |
| 502 | `GIT_UNAVAILABLE` | The Git server cannot be reached |

Run the tests with `go test ./...`; they do not need the stack.

### Addresses

| What | Where |
|---|---|
| API | http://localhost:8080/api |
| Gitea | http://localhost:3000 (user `dev`, password `local-dev-only`) |
| Argo CD | http://argocd.localhost:8088 (no login, read-only) |
| An environment | `http://<name>.testings.localhost:8088` |
| Image registry | `localhost:5001` |
| Kubernetes | `export KUBECONFIG=$PWD/deploy/local/.state/kubeconfig.yaml` |

In Safari, `*.localhost` addresses may not work; use Chrome or Firefox.

### Troubleshooting

- **Timeouts, or everything is very slow:** Docker is out of memory. Delete unused environments or give Docker more.
- **The smoke test waits for an image and times out:** the build failed. See the repository's Actions tab in Gitea.
- **An environment does not come up:** `docker compose -f deploy/local/compose.yaml exec k3s kubectl get pods -n env-<name>`

> **Warning:** the CI runner can control your Docker. Only run code you trust in it.
