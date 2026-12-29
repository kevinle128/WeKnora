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
| `postgres-backup` CronJob, daily at 03:00 (Asia/Ho_Chi_Minh) | the image of `postgres` | none | `weknora-backups` 5 Gi at `/backups` |

Every workload has one replica. A deploy of `app` stops the API until the new pod is ready.
The web UI has no host port: Tailscale serve on the node sends requests to the `clusterIP` of
`frontend`. The claims carry `Prune=false`, so Argo CD does not delete them.

## Secret

The Secret `weknora-env` is made by hand in the namespace. Its keys:

`DB_USER`, `DB_PASSWORD`, `REDIS_PASSWORD`, `HADONG_OCR_TOKEN`, `HADONG_OCR_BASE_URL`,
`LANGFUSE_HOST`, `LANGFUSE_PUBLIC_KEY`, `LANGFUSE_SECRET_KEY`, `SSRF_WHITELIST_EXTRA`,
`SYSTEM_AES_KEY`

`SYSTEM_AES_KEY` encrypts the API keys that are stored in the database:

- It has exactly 32 characters. The init container `check-key` stops the pod otherwise.
- It is made once and kept in the vault.
- Never remove or replace it while values in the database are encrypted. The app cannot read them
  without it, and a model that is then saved loses its stored key.
- To go back, decrypt the values first, and revert the pull request that added the key after that.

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

## Backup and restore

`postgres-backup` writes `weknora-<date>-<time>.dump` (`pg_dump`, custom format) to the claim
`weknora-backups` and keeps the newest 7. A dump holds only the database, not the uploaded files
of `data-files`. A dump made after the stored keys were encrypted holds the model and API keys
encrypted and needs `SYSTEM_AES_KEY`; an older dump holds them in plain text.

To restore, use a server that runs the ParadeDB image of `postgres.yaml` (the dump needs its
extensions) and does not have the database `WeKnora`. Copy the dump into the container of that
server and open a shell there, where `POSTGRES_USER` is the superuser. Put the real file name in
the first command, then run both:

```sh
pg_restore -U "$POSTGRES_USER" --create -d postgres < weknora-YYYYMMDD-HHMMSS.dump
psql -U "$POSTGRES_USER" -d postgres -c 'ALTER DATABASE "WeKnora" SET search_path TO public, paradedb;'
```

The second command sets the `search_path` of the old database again, because the PostGIS
extensions change it.

## Not in Git

The repository is public, so no server address and no private host name is here.

- The values of `weknora-env`: passwords, tokens and private host names.
- The folders of the volumes on the node. They are made by hand before data arrives.
- The Tailscale serve rule for the web UI.
