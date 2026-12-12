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
- [ ] Push to a branch, then redeploy: never `Ready` until the new commit is live. *(Unit tested; not yet run live.)*
- [x] With the cluster stopped, listing still works and shows `Unknown`.
- [x] Set `expiresAt` in the past: the environment is removed. *(Live: the app container deleted one within a minute, commit `delete by expiry`.)*
- [x] A test fails if `openapi.yaml` and the router list different routes.
- [ ] From Swagger UI, log in, then create and delete an environment. *(The page loads with every route; not yet clicked through.)*

The open live checks each need room for one more environment: with 4 GB, the stack holds about 3.

## Step 5 — Frontend

- [x] Scaffold `web/` with a dev proxy to the API; build the views in §9.

**Check:** in a browser, two users and an admin can complete every requirement in §1.

Checked in the browser: login, list and "only mine", details, edit form, redeploy by an admin on another user's environment, catalog add and delete, and create errors. The details page followed a full create → `Ready` → delete → gone; that create and delete were sent through the API, because the browser automation stopped delivering clicks.

## Step 6 — Wrap-up

- [x] One image (`Dockerfile`): the Go API also serves the built web app (`WEB_DIR`).
- [x] `app` service in `deploy/local/compose.yaml`; `up.sh` builds it before Kubernetes starts and runs it last. Inside the network it uses `GIT_URL_REWRITE`, `REGISTRY_URL` and `KUBE_SERVER`.
- [x] README: how to run everything from a clean machine; `api.sh` and `npm run dev` for working on the code.
- [x] Bring the rules files in line with §8 "Differences from the rules files".

**Check:** someone else gets a running environment using only the README. *(`up.sh` built and started the app, and the smoke test passed, on a stack that had just been reset. Not yet tried on another machine.)*

## Assumed values

Environments last 7 days, and each user may have 3 (§7). Change freely.
