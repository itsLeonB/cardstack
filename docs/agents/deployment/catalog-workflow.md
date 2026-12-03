# Deploy the catalog worker on Dokploy

## 1. Create the Compose service

- Record explicit host/deployment approval in the deployment request before provisioning
- Select **Docker Compose**, not Application or Docker Stack
- Select the repository and release branch
- Set **Compose Path**: `catalog-worker.compose.yaml`
- Disable automatic deployment during setup
- Keep the API on Railway

## 2. Keep the Compose cache volume

- Compose creates `cardstack-catalog-cache`; no host command or environment setting needed
- Mount: `/home/nonroot/.cache/cardstack`
- New volume: ownership and mode `0700` from the image; writable by UID `65532`
- Keep the volume across deployments; never run `docker compose down -v`

## 3. Set worker credentials

| Setting | Value |
| --- | --- |
| `DB_HOST` | Direct/session endpoint; no transaction pooler |
| `DB_PORT` | Database port; default `5432` |
| `DB_USER`, `DB_PASSWORD`, `DB_NAME` | Runtime database credentials |
| `CATALOG_WORKER_TOKEN` | Shared secret with the API |
| `R2_ACCOUNT_ID`, `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_BUCKET` | Catalog image bucket credentials |
| `IMAGE_BASE_URL` | Public image origin |
| `GEMINI_API_KEY` | Paid Gemini key |
| `EMBEDDING_MODEL` | Required; match the API’s effective value, including its default (`gemini-embedding-2`) |
| `R2_ENDPOINT` | Optional endpoint override |

- Template: `APP_ENV=production`, `APP_PORT=8080`, `PGSSLMODE=verify-full`
- Exclude Clerk, Admin, scan-photo and edge secrets
- Apply required application migrations separately; never apply the rewritten catalog migration over discarded migration versions

## 4. Configure access and deploy

1. Add an HTTPS domain for service `catalog-worker`, port `8080`
2. Stop the failed Application worker; disable its automatic deployment
3. Deploy one Compose worker
4. Set the API’s `CATALOG_WORKER_URL` to the worker’s HTTPS origin
5. Set the API’s `CATALOG_WORKER_TOKEN` to the same secret; redeploy the API

## 5. Verify before catalog work

- [ ] `GET /health` returns `200`
- [ ] Unauthenticated `POST /internal/catalog-runs/00000000-0000-0000-0000-000000000001/start` returns `401`
- [ ] Chrome starts with its sandbox enabled
- [ ] Cache remains writable after restart
- [ ] Graceful shutdown completes within `30s`

## Run and recover

- Record separate approval for live catalog work in the deployment request before Start/Restart
- **Start**: create a catalog run
- **Restart**: resume the failed/interrupted step on the same run
- Process restart: no automatic command continuation
- Unknown Gemini acceptance: manual Restart can cause a duplicate charge

## Fix namespace startup errors

- Keep the checked-in [seccomp profile](../../../backend/infra/catalog-worker/README.md)
- After profile edits, recreate the worker with `--force-recreate` in the existing Dokploy Compose project; keep the cache volume
- Recheck sandbox startup and cache retention; plain restart does not reload the profile
- Check host AppArmor and unprivileged user-namespace support if startup still fails
- Never enable privileged mode, `CAP_SYS_ADMIN`, `seccomp=unconfined` or `--no-sandbox`
- Never delete browser profiles or locks to force startup

## Local checks

- Passed: YAML, Compose Chrome startup, full worker runtime checks
- Passed: sandbox, authentication, idle SQL silence, retained profile, graceful stop, crash restart
- Not checked: Dokploy host, production TLS, production storage or live providers
- Scope: [approved runner plan](../../../.scratch/catalog-workflow/simplified-runner.md)
