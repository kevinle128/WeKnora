# WeKnora on K3s

Kustomize base for the namespace `weknora`. Argo CD deploys it from `main`, path `deploy/k8s`.

## Workloads

| Workload | Image | Address | Volume (`local-path`) |
|---|---|---|---|
| `app` Deployment, `Recreate` | `ghcr.io/kevinle128/weknora-app` | `app:8080`; host port 8180 of the node | `data-files` 10 Gi at `/data/files` |
| `docreader` Deployment | `ghcr.io/kevinle128/weknora-docreader` | `docreader:50051` | `emptyDir` at `/tmp/docreader` |
| `frontend` Deployment | `ghcr.io/kevinle128/weknora-ui` | `frontend:80`, fixed `clusterIP` `10.43.0.141` | none |
| `postgres` StatefulSet | `paradedb/paradedb`, pinned by digest | `postgres:5432` | `data` 10 Gi |
| `redis` Deployment, `Recreate`, AOF on | `redis:7.0-alpine`, pinned by digest | `redis:6379` | `redis-data` 1 Gi at `/data` |

Every workload has one replica. A deploy of `app` stops the API until the new pod is ready.
The web UI has no host port: Tailscale serve on the node sends requests to the `clusterIP` of
`frontend`. The claims carry `Prune=false`, so Argo CD does not delete them.

## Secret

The Secret `weknora-env` is made by hand in the namespace. Its keys:

`DB_USER`, `DB_PASSWORD`, `REDIS_PASSWORD`, `HADONG_OCR_TOKEN`, `HADONG_OCR_BASE_URL`,
`LANGFUSE_HOST`, `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY`, `SSRF_WHITELIST_EXTRA`

## Deploy

A merge to `main` runs `.github/workflows/deploy-k8s.yml`. It builds the images whose sources
changed since the commit in their `newTag` (`.github/scripts/changed-services.sh`), pushes them
to GHCR, and commits the new tags to `kustomization.yaml`. Argo CD then applies that commit.

A manual run of the workflow has two inputs: `deploy` (commit the tags) and `all` (build the
three images).

`argocd-application.yaml` is not part of the Kustomize base. Apply it by hand once, after the
data is in the namespace; before that, self-heal would start the app on an empty database.

## Rollback

Revert the tag commit on `main` and keep `[skip ci]` in the message of the revert. Argo CD then
applies the old tags. The source on `main` is still the newer one, so the next push builds and
deploys it again: revert or fix the source change before that push.

A rollback does not undo a database migration.

## Not in Git

The repository is public, so no server address and no private host name is here.

- The values of `weknora-env`: passwords, tokens and private host names.
- The folders of the volumes on the node. They are made by hand before data arrives.
- The Tailscale serve rule for the web UI.
