# Architecture — Testing Environments (PoC)

A web app where users create isolated, temporary copies of a set of services, each on a branch of their choice.

**Core idea:** one environment is one YAML file in a Git repository. The API only writes, changes and deletes that file. Argo CD does everything else.

Build order and acceptance checks: [docs/implementation-plan.md](docs/implementation-plan.md).

## 1. Requirements

- Users log in.
- Users see all environments, and can filter to their own.
- Users create an environment: pick a name, then services and a branch for each.
- The owner or an admin can update or delete an environment.
- Admins manage the list of available services.
- Each environment gets its own URL, for example `demo.testings.company-url.com`.
- A service can ask for its own seeded PostgreSQL or MongoDB database, and for RabbitMQ, on servers shared by all environments.

## 2. How it works

```mermaid
flowchart LR
  UI[Vue SPA] --> API[Go API]
  API -- "commit envs/demo.yaml" --> G[(GitOps repo)]
  API -- "read branches and service config" --> S[(Service repos)]
  S -- "CI on every push" --> R[(Image registry)]
  ACD[Argo CD ApplicationSet] -- polls --> G
  ACD -- "sync Helm chart" --> NS["Namespace env-demo"]
  R -- "image pull" --> NS
  API -. "read status only" .-> ACD
```

| Action | What the API does | What Argo CD does |
|---|---|---|
| Create | Adds `envs/<name>.yaml` | Creates the Application, namespace and workloads |
| Update / redeploy | Rewrites the file with new commit SHAs | Rolls out the difference |
| Delete / expire | Removes the file | Deletes the Application and its namespace |

The API **never writes to Kubernetes**. It has read-only cluster access, used to report status.

## 3. Decisions

| # | Decision | Why | Revisit when |
|---|---|---|---|
| D1 | Git is the only store for environments and the service catalog. **No database.** | Saving to both a database and Git creates consistency bugs. Git also gives an audit log and conflict detection. | We need search, history queries, or have hundreds of environments |
| D2 | **No RabbitMQ or task processor in the platform.** | Argo CD already retries and reconciles, so there is no background work left to queue. | The platform gains slow work that Argo CD cannot do |
| D3 | One Argo CD **ApplicationSet** with a Git file generator | The platform never creates Argo CD objects itself | — |
| D4 | One shared **Helm chart**. **No Terraform.** | Argo CD does not run Terraform, and one chart avoids a template per service | A service does not fit the chart |
| D5 | CI in each service repo builds an image on **every push**, tagged with the full commit SHA | The platform never triggers builds. It only checks whether the image exists; meanwhile Kubernetes keeps retrying the pull. CI is therefore not abstracted: each provider just needs its own pipeline file. | Building every branch costs too much |
| D6 | Environments are **pinned to commits**; update means "redeploy latest" | Reproducible: nothing changes under a tester | Users ask for auto-redeploy |
| D7 | Each environment is a **full copy** of the selected services | Much simpler than routing to a shared baseline | Cluster cost becomes a problem |
| D8 | One PostgreSQL, one MongoDB and one RabbitMQ **shared by all environments**, outside Kubernetes; each environment gets its own databases, vhost and users on them (§5.7) | A server per environment was most of an environment's memory, and slow to start. No opt-out. | A service needs its own server version or extensions |
| D9 | The platform talks to **any Git server through the Git protocol** and **any image registry through the OCI API** | Both are standards, so one implementation each covers GitHub, GitLab, Azure DevOps and Gitea | A feature needs a provider-specific API |
| D10 | Polling everywhere, no webhooks | Works with every provider and needs no inbound access | Polling becomes too slow |
| D11 | Users come from a local file with bcrypt hashes; login returns a JWT | Enough for a PoC | Before real users: switch to OIDC |
| D12 | The local stack uses **Gitea and `registry:3`** in Docker Compose | Self-contained and repeatable, with no accounts. Gitea is far lighter than GitLab. | — |

**Not in the PoC:** OIDC, TLS, NetworkPolicy, ResourceQuota, secret management, idle shutdown, image scanning, image cleanup, multiple clusters, metrics, high availability.

## 4. Repositories

| Repository | Contents |
|---|---|
| `testing-envs` (this one) | Go API, the Vue app in `web/`, the local stack in `deploy/local/`, and the source of the example repos in `examples/` |
| `argo-cd-devops` | The GitOps repo, below |
| Mock services (at least two) | Code, `Dockerfile`, CI workflow, `.devops/testing-env.yaml` |

Locally, `deploy/local/up.sh` creates `argo-cd-devops` and the mock services in Gitea from `examples/`.

```text
argo-cd-devops/
  bootstrap/            applied once by hand
    appproject.yaml
    applicationset.yaml
    shared.yaml         the Application for shared/
  charts/testing-env/   the shared Helm chart
  shared/               what sets up each environment's databases and vhost (§5.7)
  catalog/<service>.yaml    written by the API
  envs/<name>.yaml          written by the API
```

Chart changes on `main` affect every running environment. `envs/` is written only by the API: one malformed file stops the ApplicationSet from updating **all** environments.

## 5. Contracts

### 5.1 Names

| Item | Rule |
|---|---|
| Environment name | `^[a-z][a-z0-9]{2,29}$`, unique |
| Service name | `^[a-z][a-z0-9-]{1,29}$` and not ending in `-`; `env` is reserved (the environment's Ingress) |
| Username | `^[a-z][a-z0-9]{1,29}$` (used as a Kubernetes label) |
| Namespace and Argo CD Application | `env-<name>` |
| Host | `<name>.<BASE_DOMAIN>` (local: `testings.localhost`, ingress on port 8088) |
| Service host | `<name>-<service>.<BASE_DOMAIN>`, for every service. One DNS level, so one wildcard record and certificate cover every host; environment names have no `-`, so hosts never clash; at most 61 characters. |
| Image | `<catalog image>:<40-character commit SHA>` |
| Database and its user | `<env>_<service>`, with `-` as `_`, in PostgreSQL or MongoDB. Environment names have no `_`, so the prefix `<env>_` belongs to one environment. |
| RabbitMQ vhost and user | `<env>` |

Check names against these patterns before using them in a file path.

### 5.2 Service catalog — `catalog/<service>.yaml`

```yaml
name: orders
repo: http://localhost:3000/dev/orders.git   # any Git URL
image: localhost:5001/orders                 # any OCI registry
```

### 5.3 Service config — `.devops/testing-env.yaml` in each service repo

Read at the selected commit. Reject unknown fields.

```yaml
version: 1
port: 8080
healthPath: /health        # optional; HTTP readiness probe
route: /api                # optional; URL prefix on the environment host. Not stripped.
                           # Omit for internal-only services.
dependsOn: [users]         # optional; must also be selected in the environment
env:                       # optional; never put secrets here
  PUBLIC_URL: "${ENV_URL}/api"
postgres:                  # optional; same shape for mongo
  seed: [.devops/seed/01-init.sql]   # .sql/.sh for postgres, .js/.sh for mongo
rabbitmq: true             # optional; the environment's vhost, shared by its services
```

- The only placeholders are `${ENV_NAME}`, `${ENV_URL}` (scheme, host and port) and `${SERVICE_URL:<service>}`, the address of another service in the same environment (`MISSING_DEPENDENCY` if it is not selected).
- Every service also gets its own host, `<env>-<service>.<base domain>`, serving from `/`: for frontends, Swagger pages and anything that wants the root.
- **Frontends:** an image is built once per commit and used by every environment, so a frontend cannot have an environment's API address built in. Either serve it next to a proxy that forwards `/api/...` to `http://<service>` (same origin, no CORS; see `examples/services/web`), or write a runtime config file from `env` when the container starts, using `${SERVICE_URL:<service>}`.
- Services reach each other at `http://<service>`.
- Placeholders work in `env` and in seed files. In seeds, any other `${...}` is left alone, since a `.sh` seed may use it.
- The chart sets `POSTGRES_URL`, `MONGO_URL` and `RABBITMQ_URL` for whatever was enabled, each with the environment's own user (§5.7). The database is part of each URL and differs per environment, so services must take it from there, never use a fixed name.
- Seed scripts total at most 256 KiB per service. Each runs once, in file name order, as the service's own user, like a migration: to change one that already ran, add a new file.

### 5.4 Environment file — `envs/<name>.yaml`

It is also the Helm values file. It holds everything needed to deploy, so it never depends on a branch moving.

```yaml
name: demo
owner: alice
host: demo.testings.localhost
createdAt: "2026-01-10T09:00:00Z"
expiresAt: "2026-01-17T09:00:00Z"
services:
  - name: orders
    branch: feature-x
    commit: 3f2a9c1e5b7d8f0a1c2e4d6b8a9f0e1d2c3b4a5f
    image: localhost:5001/orders
    port: 8080
    healthPath: /health
    route: /api
    host: demo-orders.testings.localhost   # set by the API; the chart gives it an Ingress
    env:
      PUBLIC_URL: http://demo.testings.localhost:8088/api   # placeholders already replaced
    postgres:
      seed:
        01-init.sql: |
          CREATE TABLE orders (id int);
    rabbitmq: true
```

Always write it with a YAML library, so values such as an all-digit SHA are quoted correctly.

### 5.5 ApplicationSet

The real files are in [`examples/argo-cd-devops/bootstrap`](examples/argo-cd-devops/bootstrap). The parts that matter:

- The Git file generator reads `envs/*.yaml` every 30 seconds; each file becomes one Application, `env-<name>`.
- The same file is passed to the chart as its Helm values.
- The Application has the `resources-finalizer.argocd.argoproj.io` finalizer. Without it, delete leaves everything running.
- Sync is automated, with `prune` and `selfHeal`.

The `testing-envs` AppProject allows only this source repo, only `env-*` destination namespaces plus `shared` (for seeds and the Jobs of §5.7), and `Namespace` as the only cluster-scoped kind. A separate Application, `shared` (`bootstrap/shared.yaml`), deploys the shared servers from `shared/`. Set `timeout.reconciliation: 30s` in `argocd-cm`.

### 5.6 Helm chart

The real chart is in [`examples/argo-cd-devops/charts/testing-env`](examples/argo-cd-devops/charts/testing-env).

| Resource | One per | Notes |
|---|---|---|
| Namespace | environment | **Must be a chart template.** Argo CD's `CreateNamespace=true` does not delete the namespace afterwards. |
| Deployment + Service | service | The Service listens on port 80 and forwards to `port`. Name = service name. |
| Ingress `env` | environment | The environment host, with one path per service that has a `route` |
| Ingress `<service>` | service | Its own `host`, at `/` |
| ConfigMap `env-<env>-<service>-<postgres\|mongo>-seed` in `shared` | service with seeds | Read by the setup Job |
| RoleBinding `provisioner` | environment that uses a server | Lets the setup Job write the Secret `backing` here, and nowhere else |
| Job `env-<env>-setup` in `shared` | environment that uses a server | Argo CD `Sync` hook; see §5.7 |
| Job `env-<env>-drop` in `shared` | environment | Argo CD `PostDelete` hook; see §5.7 |

- Sync waves order a sync: namespace (-3), seeds and RoleBinding (-2), setup Job (-1), everything else (0). So the services start only once their databases exist.
- Every container has CPU and memory requests and limits.
- Every resource is labeled `app=testing-envs`, `owner`, `env`; service resources also get `service`.

### 5.7 Shared servers

One PostgreSQL, one MongoDB and one RabbitMQ (with its management API) serve every environment. They are **outside Kubernetes**, like the managed services they would be anywhere real (RDS, Atlas, Amazon MQ); locally they are Docker Compose services. The chart only knows their host names (`servers` in its values).

[`examples/argo-cd-devops/shared`](examples/argo-cd-devops/shared), deployed by the Application `shared`, holds the rest in the namespace `shared`: the provisioner scripts, their ServiceAccount, and the ClusterRole the environments bind. The admin passwords are in the Secret `shared/admin`, which is never in Git (locally `up.sh` creates it; anywhere real External Secrets or Sealed Secrets). Only the Jobs below read it; environment namespaces never see it, and neither do seed scripts.

- **Setup** (`env-<env>-setup`, on every sync): for each service, creates the database and its user if missing, sets the password, removes `PUBLIC`'s access to the database, and runs the seeds not yet recorded in its `testing_env_seeds` table or collection. Then creates the vhost and its user, and writes every URL to the Secret `backing` in the environment's namespace, which the Deployments read. It is idempotent. The MongoDB part runs in one `mongosh` process, which is slow to start and takes about 150 MB.
- **Passwords** are derived from the key in `admin` and the user name (SHA-256), so every step computes the same one without storing it. Each user owns only its own database or vhost.
- **Drop** (`env-<env>-drop`, after the Application is deleted): drops every database and user named `<env>_*`, and the vhost and user `<env>`, whichever services the environment had. Argo CD renders the chart to run it after the file is gone, so the ApplicationSet also passes `name` and `owner` directly and ignores the missing values file. If the Job fails, those names find the leftovers.
- Never load real data: the servers are shared by every tester.

## 6. Status

Status is **calculated on each read and never stored**. First matching row wins:

| Status | Condition |
|---|---|
| `Unknown` | The cluster cannot be reached (still return the environment, not a 500) |
| `Deleting` | No file, but the Application exists |
| `Pending` | File exists, no Application yet |
| `Failed` | Application health is `Degraded`, or its last operation is `Failed` or `Error`, and all images are in the registry |
| `Ready` | `Synced`, `Healthy`, **and** every expected image is in `status.summary.images` |
| `WaitingForImage` | An expected image is not in the registry yet |
| `Deploying` | Anything else |

- The image check stops an environment from showing `Ready` for old code just after an update.
- If the registry cannot be reached, assume the images exist. Cache a positive answer forever: the tag is a commit SHA.
- A build that failed also shows as `WaitingForImage`; the platform cannot tell the difference.
- `Failed` is not final: it clears if the problem goes away, such as a late image arriving.
- Per-service status comes from the Deployments and pods in the namespace, including the waiting reason (for example `ImagePullBackOff`). Do not use the Application's resource list: Argo CD 3 no longer stores health there by default.
- `Deleting` entries have only a name, plus an owner from the Application label.

## 7. API

JSON, under `/api`. All routes except login need `Authorization: Bearer <jwt>`.

| Route | Access | Success |
|---|---|---|
| `POST /login` | public | 200 `{token}` |
| `GET /me` | any user | 200 `{username, role}` |
| `GET /environments?owner=me` | any user | 200, list |
| `POST /environments` | any user | 201 |
| `GET /environments/{name}` | any user | 200, with per-service status |
| `PUT /environments/{name}` | owner, admin | 200 |
| `DELETE /environments/{name}` | owner, admin | 202 |
| `GET /services` | any user | 200 |
| `GET /services/{name}/branches` | any user | 200 |
| `PUT /services/{name}` | admin | 200, create or replace |
| `DELETE /services/{name}` | admin | 204; running environments are unaffected |

```jsonc
// POST /environments. PUT takes the same body without "name".
{ "name": "demo", "services": [{ "name": "orders", "branch": "feature-x" }] }

// Response
{ "name": "demo", "owner": "alice", "status": "Deploying",
  "url": "http://demo.testings.localhost:8088",
  "createdAt": "2026-01-10T09:00:00Z", "expiresAt": "2026-01-17T09:00:00Z",
  "services": [{ "name": "orders", "branch": "feature-x", "commit": "3f2a9c1e...",
                 "status": "Deploying", "message": "ImagePullBackOff" }] }
```

**Create** runs these steps within the request:

1. Validate the name and the owner's limit (3 environments).
2. Look up each service in the catalog and fetch the tip of its branch.
3. Read and validate its service config and seeds at that commit.
4. Check that `dependsOn` is satisfied and no two services share a `route`.
5. Commit `envs/<name>.yaml`.

**PUT** repeats steps 2–5 and resets the expiry. Sending the same body again means "redeploy the latest commits and extend".

| Status | Codes |
|---|---|
| 400 | `INVALID_INPUT` |
| 401 / 403 | `UNAUTHENTICATED` / `FORBIDDEN` |
| 404 | `ENV_NOT_FOUND`, `SERVICE_NOT_FOUND` |
| 409 | `ENV_EXISTS`, `ENV_DELETING`, `ENV_LIMIT_REACHED`, `CONFLICT` |
| 422 | `BRANCH_NOT_FOUND`, `INVALID_SERVICE_CONFIG`, `MISSING_DEPENDENCY`, `ROUTE_CONFLICT` |
| 502 | `GIT_UNAVAILABLE` |
| 500 | `INTERNAL` |

`ENV_DELETING` means the name is free in Git, but the cluster still has its Application or namespace.

Errors use the shape `{"error": "...", "code": "..."}`.

**Expiry:** environments last 7 days. Every 10 minutes the API removes expired files, through the same code path as delete.

## 8. Code structure

Follows the layers in `CLAUDE.md`.

```go
// domain/
type EnvironmentRepository interface { // Git: envs/*.yaml
    Get(ctx context.Context, name string) (*Environment, error)
    List(ctx context.Context) ([]*Environment, error)
    Create(ctx context.Context, env *Environment, actor string) error
    Delete(ctx context.Context, name, actor string) error
}

// Also: ServiceRepository (Git: catalog/*.yaml) and UserRepository (local file).

// application/
type SourceControl interface { // service repos, on any Git server
    Checkout(ctx context.Context, repoURL, branch string) (Source, error) // tip of the branch
}

type Source interface { // a repository at one commit
    Commit() string
    ReadFile(path string, maxBytes int64) ([]byte, error)
}

type ImageRegistry interface {
    Exists(ctx context.Context, image, tag string) (bool, error)
}

type StatusReader interface { // cluster, read-only
    Get(ctx context.Context, name string) (Observed, error)
    List(ctx context.Context) ([]Observed, error)
}
```

| Package | Implements |
|---|---|
| `infrastructure/git` | `SourceControl`, `EnvironmentRepository` and `ServiceRepository`, using `go-git` |
| `infrastructure/registry` | `ImageRegistry`: one `HEAD /v2/<image>/manifests/<tag>` request |
| `infrastructure/k8s` | `StatusReader`, using the `client-go` dynamic client |
| `infrastructure/userfile` | `UserRepository` |

A provider-specific adapter (for example one using the GitLab API) is only another implementation of these interfaces. `go-git` has had compatibility problems with Azure DevOps, so test that before promising support.

**GitOps repo:** keep one clone, in memory. Every write runs under a mutex: pull, check, change the file, commit, push. If the push is rejected, reset to the remote and start again, 3 times at most, then return `CONFLICT`. Creating checks that the file does not exist (`ENV_EXISTS`); updating reads the latest file first. Reads use the same clone, pulled at most every 10 seconds. Commit message: `env(demo): create by alice`.

**Service repos:** `Checkout` finds the branch with `ls-remote`, then fetches its tip into memory. The commit and the files come from the same fetch, so they always match.

### Configuration

| Variable | Example |
|---|---|
| `LISTEN_ADDR` | `127.0.0.1:8080` (default); `:8080` in the image |
| `BASE_DOMAIN` | `testings.localhost` |
| `BASE_PORT` | `8088`; empty means 80 |
| `GITOPS_REPO` | `http://localhost:3000/dev/argo-cd-devops.git` |
| `GIT_USERNAME`, `GIT_TOKEN` | HTTPS credentials: write on the GitOps repo, read on service repos. Sent only to the host of `GITOPS_REPO`. |
| `REGISTRY_USERNAME`, `REGISTRY_PASSWORD` | Optional; sent only to `REGISTRY_URL`. A registry that answers anything but found or not found, such as one that wants a token, counts as "image exists". |
| `JWT_SECRET` or `JWT_SECRET_FILE` | At least 32 random bytes, or a file holding them; tokens last 8 hours |
| `USERS_FILE` | `users.yaml`: username, bcrypt hash, role. Git-ignored. |
| `KUBECONFIG`, `KUBE_CONTEXT` | Standard lookup; the context defaults to the current one. Needs only get and list on Argo CD Applications, namespaces, Deployments and pods. |
| `KUBE_SERVER` | Optional. Replaces the kubeconfig's server address, such as `https://k3s:6550` from inside a container. The cluster's certificate must be valid for that name. |
| `ARGOCD_NAMESPACE` | `argocd` (default) |
| `REGISTRY_URL` | Optional. If set, every image check goes there, such as `http://registry:5000` from inside a container. Otherwise the registry is the first part of the image name. |
| `EXPIRY_INTERVAL` | `10m` (default) |
| `GIT_URL_REWRITE` | Optional. `from=to[,from=to]`: changes the start of service repository URLs before fetching, like git's `insteadOf`. Locally in a container: `http://localhost:3000/=http://gitea:3000/`. |
| `WEB_DIR` | Optional. The built web app, served next to `/api`; `/web` in the image. |

### Differences from the rules files

`CLAUDE.md`, `AGENTS.md`, `.cursorrules` and `docs/rules.md` now say the same; if they drift, **this document wins**:

- No `Orchestrator` that creates Kubernetes resources; `EnvironmentRepository` plus `StatusReader` replace it.
- No `DockerClient`; CI builds images.
- No `PostgresEnvRepo`, migrations or database test containers.
- A missing or invalid token returns 401. 403 is for a valid user without permission.

## 9. Frontend

Vue 3, Vite, Vue Router. Plain `fetch`, no state library.

| View | Contents |
|---|---|
| Login | Form |
| Environments | List with status, owner and expiry; "mine" filter; polls every 10 seconds |
| Create / edit | Name, services, branch for each service |
| Details | URL, per-service status, commit, message; redeploy, edit, delete |
| Services (admin) | Catalog CRUD |

Layout: left navigation, user menu at the top. Destructive actions ask "Sure?" inline, not in a browser dialog. The token is kept in `localStorage`; a 401 sends the user back to the login page. In development, Vite forwards `/api` to the API. In the image, the Go binary serves the built files (`WEB_DIR`) from the same origin, so there is no CORS.

## 10. Local stack

`deploy/local/up.sh` starts everything. It needs Docker, Git and curl, and about 6 GB of Docker memory with nothing else running (k3s with Argo CD takes about 2 GB of it). `deploy/local/smoke.sh` tests it end to end.

| Compose service | Job | From the host | From containers and pods |
|---|---|---|---|
| `gitea` | Git server and CI | `localhost:3000` | `gitea:3000` |
| `runner` | Runs CI jobs, building with the host's Docker | — | — |
| `registry` | Images | `localhost:5001` | `localhost:5001` (mirrored to `registry:5000`) |
| `k3s` | Kubernetes, with Argo CD and the environments | `localhost:6550` | `k3s:6550` |
| `postgres`, `mongo`, `rabbitmq` | The shared servers (§5.7) | — (use `docker compose exec`) | `<name>.shared.internal` |
| `app` | The API and the web app, built from the `Dockerfile` | `localhost:8080` | — |

Environments are at `http://<name>.testings.localhost:8088`. For working on the code, `deploy/local/api.sh` and `npm run dev` run the API and the web app on the host instead; `api.sh` stops the `app` container first, since both use port 8080.

How the networking works:

- **Image names** are `localhost:5001/...` everywhere. Docker trusts `localhost` registries without TLS, and `k3s/registries.yaml` redirects that name inside Kubernetes.
- **Pods** do not inherit the Compose DNS, so `k3s/coredns-custom.yaml` maps `gitea` and `*.shared.internal` to their fixed IPs.
- **The `app` container** reaches the others by their Compose names. The catalog and image names still say `localhost`, so it sets `GIT_URL_REWRITE`, `REGISTRY_URL` and `KUBE_SERVER` (the k3s certificate already includes the name `k3s`, its hostname).
- **Your kubeconfig is never changed.** Scripts run `kubectl` inside the k3s container; the kubeconfig for the API is `deploy/local/.state/kubeconfig.yaml`.

Argo CD is the full install, so its web UI can show what each environment is doing: http://argocd.localhost:8088, without login and read-only. Single sign-on (dex) and notifications are scaled to zero to save memory.

The runner mounts the Docker socket, so CI jobs control the host's Docker. Only run code you trust.
