# Implementation plan

Implements [ARCHITECTURE.md](../ARCHITECTURE.md); section references (§) point there. Each step ends with a check that must pass before the next one starts.

Steps 1–2 prove the GitOps half **before any platform code**, because that is where the risk is. The rest is an ordinary CRUD app.

## Step 1 — Local stack

Files: `deploy/local/`, `examples/services/`.

- [x] Docker Compose with Gitea, a CI runner, an image registry and k3s.
- [x] Mock service `users`: MongoDB with a seed.
- [x] Mock service `orders`: PostgreSQL with a seed, RabbitMQ, and calls `users`.
- [x] CI workflow that builds an image for every push.
- [x] `up.sh`: starts everything, seeds the repos, installs Argo CD. Safe to run again.

**Check:** `deploy/local/up.sh` finishes, and both images appear in the registry.

## Step 2 — GitOps without the platform

Files: `examples/argo-cd-devops/`.

- [x] Shared Helm chart, AppProject, ApplicationSet (§5.5, §5.6).
- [x] `smoke.sh`: create, check, delete.

**Check:**

- [x] `deploy/local/smoke.sh` passes.
- [x] Two environments run at once with separate data.
- [x] Changing one commit SHA rolls out only that service.
- [x] A SHA that does not exist fails, then recovers once corrected.

## Step 3 — API: create, list, delete

- [x] Go module, config loading that fails fast, `cmd/api`, `golangci-lint` config.
- [x] Domain: `Environment`, `Service`, `User`, errors, name validation.
- [x] `infrastructure/git`: environment repository, catalog repository, `SourceControl`. Test against bare repos in a temp directory, with no server.
- [x] Application: create, list, get and delete, with every validation in §7.
- [x] Presentation: routes, error mapping, login, JWT middleware. Owner and admin checks go in the application layer.

**Check:**

- [x] Unit tests cover every error code in §7, name rules, permissions, and YAML round trips (including an all-digit SHA).
- [x] Two clones writing at once: both changes survive, and a duplicate name returns `ENV_EXISTS`.
- [x] Creating with `curl` deploys a working environment; deleting removes it.
- [x] A second create with the same name returns `ENV_EXISTS`.
- [x] Another user's delete returns 403; an admin's succeeds.

## Step 4 — Status, update, expiry

- [x] `infrastructure/k8s`: `StatusReader`, using only get and list.
- [x] `infrastructure/registry`: `ImageRegistry`, tested with `httptest`.
- [x] Status rules (§6) as a pure function.
- [x] `PUT /environments/{name}`, catalog routes, branches route.
- [x] Expiry loop, stopped cleanly on shutdown.
- [x] API docs: a handwritten `openapi.yaml` served at `/api/openapi.yaml`, with Swagger UI at `/api/docs`, both without login. The README links to it.
- [x] `ENV_DELETING`: refuse to reuse a name while its Application or namespace still exists.
- [x] Addresses that work from a container: `REGISTRY_URL`, and `KUBECONFIG` / `KUBE_CONTEXT`.

**Check:**

- [x] Table test with one case per row of §6, plus "healthy but old image" giving `Deploying`.
- [x] Status goes `Pending` → `Deploying` → `Ready`, then `Deleting` → 404. *(Live, from the app container: `Pending` 15 s → `Deploying` 15 s → `Ready`, then `Deleting` 30 s → 404.)*
- [x] Push to a branch, then redeploy: never `Ready` until the new commit is live. *(Unit tested; a live check was judged not needed.)*
- [x] With the cluster stopped, listing still works and shows `Unknown`.
- [x] Set `expiresAt` in the past: the environment is removed. *(Live: the app container deleted one within a minute, commit `delete by expiry`.)*
- [x] A test fails if `openapi.yaml` and the router list different routes.
- [ ] From Swagger UI, log in, then create and delete an environment. *(The page loads with every route; not yet clicked through.)*

The open live checks each need room for one more environment.

## Step 5 — Frontend

- [x] Scaffold `web/` with a dev proxy to the API; build the views in §9.

**Check:** in a browser, two users and an admin can complete every requirement in §1.

Checked in the browser: login, list and "only mine", details, edit form, redeploy by an admin on another user's environment, catalog add and delete, and create errors. The details page followed a full create → `Ready` → delete → gone; that create and delete were sent through the API, because the browser automation stopped delivering clicks.

## Step 6 — Wrap-up

- [x] One image (`Dockerfile`): the Go API also serves the built web app (`WEB_DIR`).
- [x] `app` service in `deploy/local/compose.yaml`; `up.sh` builds it before Kubernetes starts and runs it last. Inside the network it uses `GIT_URL_REWRITE`, `REGISTRY_URL` and `KUBE_SERVER`.
- [x] README: how to run everything from a clean machine; `api.sh` and `npm run dev` for working on the code.
- [x] Bring the rules files in line with §8 "Differences from the rules files".

**Check:** someone else gets a running environment using only the README. *(`up.sh` built and started the app, and the smoke test passed, on a stack that had just been reset. Trying it on another machine is planned for later.)*

## Step 7 — A URL for each service

Today one host per environment (`demo.testings.localhost`) routes by path. Every service also gets its own host, so frontends, Swagger pages and the like work at `/` without path tricks.

- Host: `<env>-<service>.<BASE_DOMAIN>`, for example `demo-orders.testings.localhost:8088`. One level, so a single wildcard DNS record and certificate (`*.testings.example.com`) still covers everything. Environment names have no `-`, so the first `-` always separates the two; the longest is 30 + 1 + 30 = 61 characters, within the 63 of a DNS label.
- Every service gets one; no setting. `route` stays for path routing on the environment host.
- Placeholder `${SERVICE_URL:<service>}` (for example in a frontend's `API_URL`), next to `${ENV_NAME}` and `${ENV_URL}`. Only for services selected in the environment, otherwise `MISSING_DEPENDENCY`.
- Chart: one Ingress per service, named after it, next to the `env` Ingress for routes.
- API: each service in the response gets `url`. Environments created before this get it on their next redeploy.
- UI: the details page links each service's URL.
- Examples answer `/` with their name and commit, and `/health` waits for their database.
- A frontend example, `web`: nginx serves a static page and forwards `/api/orders` and `/api/users` to the services.

**Check:** each service answers at its own host at `/`; the details page links it; the smoke test calls it.

*(Done: the smoke test checks `/` on each service's host. An environment created through the API returned a URL for both services, got Ingresses `env`, `users` and `orders`, and each host answered with its own service.)*

## Step 8 — RabbitMQ between two example services

- `orders` publishes `order.created` on each new order; `users` consumes it and shows the last events at `GET /users/events`.
- The queue name comes from the service config, with the environment in it, to show the placeholders: `env: { ORDER_EVENTS_QUEUE: "${ENV_NAME}.order-created" }`.
- Smoke test: create an order, then see it in `users`.

It works on today's broker inside each environment, and becomes the test for step 9.

*(Done: the smoke test posts an order and waits for the event in `users`; in the browser, an order placed on the `web` page appeared in its event list. `GET /orders` no longer publishes a test message on every read.)*

## Step 9 — Shared databases and broker

One Postgres, one MongoDB and one RabbitMQ for all environments, instead of one of each per environment. Environments start faster and use much less memory.

- **Isolation by name:** each environment and service gets its own database and user (`<env>_<service>`, with `-` as `_`) in Postgres and MongoDB, and its own RabbitMQ vhost and user (`<env>`). Services keep reading `POSTGRES_URL`, `MONGO_URL` and `RABBITMQ_URL`; only the values change. Queue names then need no prefix, but `${ENV_NAME}` still works for anyone who wants one.
- **Placeholders in seeds:** the API replaces `${ENV_NAME}` (and the other placeholders) in seed files when it writes the environment file. Only these exact placeholders, so other `${...}` in `.sh` seeds is left alone.
- **Create and seed:** an Argo CD `Sync` hook Job, in a sync wave before the services, creates the databases, vhost and users if missing, runs each seed once (tracked in a `testing_env_seeds` table or collection), and writes the URLs to the Secret `backing` in the environment's namespace.
- **Delete:** an Argo CD `PostDelete` hook Job drops the databases, vhost and users. The ApplicationSet passes `name` and `owner` directly, so Argo CD can still render the chart once the file is gone.
- **The shared servers** run outside Kubernetes, as managed services would; locally they are Docker Compose services. `shared/` in the GitOps repo holds only the Jobs' scripts and permissions. Admin passwords are in the Secret `shared/admin`, created by `up.sh` locally and never in Git.
- **Decided:** shared servers for every service; no opt-out. A service that later needs its own server version or extensions can add one then.

**Check:** two environments on the shared servers do not see each other's data or messages (the step 8 example, run twice); deleting one drops its databases and vhost; the stack holds at least 6 environments.

*(Done: the smoke test runs two environments side by side and checks both isolation and the drop. Six more environments created at once, next to two already running, all answered within 51 seconds and were deleted and dropped within 59, with Docker at 6 GB. With 4 GB the same burst overloaded k3s, so the local requirement is now 6 GB.)*

## Assumed values

Environments last 7 days, and each user may have 3 (§7). Change freely.
