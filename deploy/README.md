# Deploy pipeline

`.github/workflows/deploy.yml` runs on push to `main` (and manually). Pushes that only touch `**/*.md`, `docs/**` or `infrastructure/**` are ignored; changes to `deploy-config.json` still trigger it. No SSH and no static AWS keys: jobs authenticate to AWS through GitHub OIDC (role ARN from `deploy-config.json` `deploy_role_arn`). The role trust is limited to `repo:dkhizhniakov/secret_santa:environment:production`, so deploy jobs must run in the `production` environment.

1. **build** - client `npm ci`, `npm run lint`, `npm test`, `npm run build`; server `go vet`, `go test` (against a Postgres 15 service container via `TEST_DATABASE_URL`), then builds the static linux/amd64 binary (`CGO_ENABLED=0`) in CI. Uploads the client build and the server binary as artifacts. No AWS access.
2. **deploy-backend** (environment `production`) - checks `deploy-config.json` has all required keys, writes secrets to SSM Parameter Store (`/secret-santa/prod/*`, SecureString), packages `release-<sha>.tar.gz` (`secret-santa-api` binary + `deploy/`), uploads it to the deploy bucket and runs `deploy/ec2-deploy.sh` on the instance through SSM Run Command (explicitly under `bash`; the SSM document itself uses `sh`). The script renders `/opt/secret-santa/.env` from SSM, builds the runtime-only image from `deploy/Dockerfile` (seconds, no Go toolchain on the 2 GB host), swaps the hardened container, health-checks `127.0.0.1:8080/api/health` (rolls back on failure) and prunes old images/build cache/releases. On a failed health check the container logs are saved on the instance in `/var/log/secret-santa/deploy-<sha>.log` (root, 0600) and are not printed to the CI log. The job ends with a public check of `https://<domain>/api/health`.
3. **deploy-frontend** (environment `production`, needs `build` and `deploy-backend`) - syncs the client build to the frontend S3 bucket (`avatars/*` is never touched; `assets/*` is immutable-cached, other files `no-cache`) and invalidates CloudFront. The new SPA goes live only after the API is healthy.

Non-secret config (DB_HOST, S3_BUCKET, CORS_ORIGINS, ...) and `DB_PASSWORD` are written to SSM by Terraform. Parameter values must not contain newlines (docker `--env-file`).

If the guard step fails, run `terraform apply` and commit the regenerated `deploy-config.json`.

## GitHub secrets required

Exactly these 8 (the deploy role may only write these SSM names):

- `JWT_SECRET`
- `ENCRYPTION_KEY` - must equal last year's value, otherwise already encrypted data (e.g. Secret Santa assignments) cannot be decrypted
- `GOOGLE_CLIENT_ID`
- `GOOGLE_CLIENT_SECRET`
- `TELEGRAM_BOT_TOKEN`
- `YANDEX_CLIENT_ID`
- `YANDEX_CLIENT_SECRET`
- `VK_CLIENT_ID`

Empty secrets are skipped (the existing SSM value is left unchanged). Prefer storing them as secrets of the `production` environment.

## Obsolete secrets - delete them

- `AWS_ACCESS_KEY_ID`
- `AWS_SECRET_ACCESS_KEY`
- `EC2_SSH_KEY`
- `DB_USER` (Terraform-managed SSM parameter)
- `DB_PASSWORD` (Terraform owns it and writes it to SSM)

## GitHub repository settings

- **Environment `production`** (Settings -> Environments): add a required reviewer (so every deploy needs approval) and restrict deployment branches to `main`. Both deploy jobs use it, and the AWS role trust requires it.
- **Branch protection on `main`**: require pull requests and the `Build and test` status check, block force pushes. Anyone who can push to `main` can deploy, so protect it.
