#!/usr/bin/env bash
# Runs as root on the EC2 instance (via SSM) from /opt/secret-santa/releases/<sha>.
# Usage: ec2-deploy.sh <sha> <deploy_bucket> <ssm_prefix> <region>
set -euo pipefail

if [ "$#" -ne 4 ]; then
  echo "usage: $0 <sha> <deploy_bucket> <ssm_prefix> <region>" >&2
  exit 2
fi

SHA="$1"
# shellcheck disable=SC2034  # kept for a stable interface
DEPLOY_BUCKET="$2"
SSM_PREFIX="${3%/}"
REGION="$4"

APP_DIR=/opt/secret-santa
RELEASE_DIR="$APP_DIR/releases/$SHA"
ENV_FILE="$APP_DIR/.env"
IMAGE=secret-santa-api
CONTAINER=secret-santa-api
KEEP=3
export AWS_DEFAULT_REGION="$REGION"

[[ "$SHA" =~ ^[0-9a-f]{7,40}$ ]] || { echo "invalid sha: $SHA" >&2; exit 2; }
[ -f "$RELEASE_DIR/secret-santa-api" ] || { echo "missing $RELEASE_DIR/secret-santa-api" >&2; exit 1; }
[ -f "$RELEASE_DIR/deploy/Dockerfile" ] || { echo "missing $RELEASE_DIR/deploy/Dockerfile" >&2; exit 1; }
cd "$RELEASE_DIR"

# ------------------------------------------------------------ env file
echo "==> Rendering $ENV_FILE from SSM $SSM_PREFIX"
umask 077
tmp_env=$(mktemp "$APP_DIR/.env.XXXXXX")
trap 'rm -f "$tmp_env"' EXIT

# AWS CLI v2 follows NextToken automatically, so this returns every page.
params=$(aws ssm get-parameters-by-path --path "$SSM_PREFIX" --recursive \
  --with-decryption --region "$REGION" --output json)

# docker --env-file has no quoting/multiline support: reject such values.
if bad=$(jq -r '.Parameters[] | select(.Value | test("[\n\r]")) | .Name' <<<"$params") && [ -n "$bad" ]; then
  echo "ERROR: values contain newline/CR (unsupported by docker --env-file): $(paste -sd, - <<<"$bad")" >&2
  exit 1
fi
# Names must be plain env var names directly under the prefix.
if bad=$(jq -r --arg p "$SSM_PREFIX/" \
    '.Parameters[] | (.Name | ltrimstr($p)) | select(test("^[A-Za-z_][A-Za-z0-9_]*$") | not)' <<<"$params") && [ -n "$bad" ]; then
  echo "ERROR: invalid parameter names under $SSM_PREFIX: $(paste -sd, - <<<"$bad")" >&2
  exit 1
fi
jq -r --arg p "$SSM_PREFIX/" \
  '.Parameters | sort_by(.Name)[] | "\(.Name | ltrimstr($p))=\(.Value)"' <<<"$params" >"$tmp_env"
unset params

n=$(wc -l <"$tmp_env")
if [ "$n" -eq 0 ]; then
  echo "ERROR: no parameters found under $SSM_PREFIX" >&2
  exit 1
fi
chmod 600 "$tmp_env"
mv -f "$tmp_env" "$ENV_FILE"
trap - EXIT
echo "    wrote $n variables"

# ------------------------------------------------------------ build
echo "==> Building $IMAGE:$SHA"
# Runtime-only image: the binary was built in CI; context is the release dir.
docker build -f deploy/Dockerfile -t "$IMAGE:$SHA" .

# ------------------------------------------------------------ swap
prev_image=""
if docker inspect "$CONTAINER" >/dev/null 2>&1; then
  prev_image=$(docker inspect --format '{{.Image}}' "$CONTAINER")
  docker tag "$prev_image" "$IMAGE:rollback"
  echo "==> Previous image tagged $IMAGE:rollback"
fi

run_container() {
  docker run -d --name "$CONTAINER" --restart unless-stopped \
    --cap-drop ALL --security-opt no-new-privileges --read-only \
    --tmpfs /tmp:rw,size=64m --memory 768m --pids-limit 256 \
    -p 127.0.0.1:8080:8080 --env-file "$ENV_FILE" \
    --log-opt max-size=10m --log-opt max-file=3 "$1" >/dev/null
}

echo "==> Replacing container"
docker stop "$CONTAINER" >/dev/null 2>&1 || true
docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
run_container "$IMAGE:$SHA"

healthy=0
for _ in $(seq 1 30); do
  if curl -fsS --max-time 3 http://127.0.0.1:8080/api/health >/dev/null 2>&1; then
    healthy=1
    break
  fi
  sleep 2
done

if [ "$healthy" -ne 1 ]; then
  # Logs may contain personal data and this output ends up in public CI logs,
  # so keep them on the instance only.
  log_dir=/var/log/secret-santa
  log_file="$log_dir/deploy-$SHA.log"
  install -d -m 0700 "$log_dir"
  ( umask 077; docker logs --tail 200 "$CONTAINER" >"$log_file" 2>&1 ) || true
  chmod 600 "$log_file" 2>/dev/null || true
  exit_code=$(docker inspect --format '{{.State.ExitCode}}' "$CONTAINER" 2>/dev/null || echo unknown)
  echo "ERROR: health check failed after ~60s (container exit code: $exit_code); logs saved on instance: $log_file" >&2
  docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
  if [ -n "$prev_image" ]; then
    echo "==> Restoring previous image" >&2
    run_container "$IMAGE:rollback" || echo "WARNING: rollback start failed" >&2
  fi
  exit 1
fi
echo "==> Healthy"

# ------------------------------------------------------------ prune
echo "==> Pruning old images and releases"
# Keep the newest $KEEP sha-tagged images (rollback tag is separate and kept).
docker images "$IMAGE" --format '{{.Tag}}' | grep -E '^[0-9a-f]{7,40}$' | while read -r tag; do
  printf '%s %s\n' "$(docker image inspect --format '{{.Created}}' "$IMAGE:$tag")" "$tag"
done | sort -r | awk -v k="$KEEP" 'NR>k {print $2}' | while read -r tag; do
  [ "$tag" = "$SHA" ] && continue
  docker rmi "$IMAGE:$tag" >/dev/null 2>&1 || true
done
docker image prune -f >/dev/null
docker builder prune -f >/dev/null 2>&1 || true

# shellcheck disable=SC2012
ls -1dt "$APP_DIR"/releases/*/ 2>/dev/null | tail -n +$((KEEP + 1)) | while read -r d; do
  [ "$(basename "$d")" = "$SHA" ] && continue
  rm -rf "$d"
done

echo "==> Deploy of $SHA complete"
