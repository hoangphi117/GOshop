#!/usr/bin/env bash
# Runs ON the VPS, piped over SSH by the `deploy-vps` job in
# .github/workflows/backend-ci.yml. The host never compiles and never needs a
# Go toolchain: CI already built the exact commit, this script only pulls it.
#
# Requires on the host (one-time, see docs/DEPLOY-VPS.md section 4):
#   docker login ghcr.io -u <user>          # PAT with read:packages
#   backend/.env with REDIS_PASSWORD etc.  # untracked, never touched here
set -euo pipefail

: "${IMAGE_TAG:?IMAGE_TAG (the commit sha to deploy) is required}"

REPO="${REPO:-$HOME/goshop}"
COMPOSE="deploy/vps/docker-compose.vps.yml"
REGISTRY="ghcr.io/hoangphi117/goshop"

cd "$REPO"
# The compose file is part of the deploy, so the working tree follows main.
# backend/.env is gitignored, so `reset --hard` cannot clobber the secrets.
git fetch --depth=1 origin main
git reset --hard FETCH_HEAD

cd backend

# --env-file is explicit on every call: compose only auto-loads `.env` when the
# project has not been recorded with a different --env-file path in
# DOCKER_CONFIG. Revoking that record left `constraint: required variable
# REDIS_PASSWORD is missing` on a host whose .env was perfectly fine.
COMPOSE_ARGS=(--env-file .env -f "$COMPOSE")

set_image() { # $1=key $2=value
  if grep -q "^$1=" .env; then
    sed -i "s|^$1=.*|$1=$2|" .env
  else
    printf '%s=%s\n' "$1" "$2" >>.env
  fi
}

# Rollback target: the image the running container is on right now.
PREV_FILE="${HOME}/.goshop_prev_deploy"
if [ "${1:-}" = "--rollback" ]; then
  if [ ! -f "$PREV_FILE" ]; then
    echo "::error::No previous deployment state found at $PREV_FILE" >&2
    exit 1
  fi
  # shellcheck disable=SC1090
  . "$PREV_FILE"
  [ -n "${PREV_BACKEND:-}" ] && set_image GOSHOP_BACKEND_IMAGE "$PREV_BACKEND"
  [ -n "${PREV_EMBEDDER:-}" ] && set_image GOSHOP_EMBEDDER_IMAGE "$PREV_EMBEDDER"
  docker compose "${COMPOSE_ARGS[@]}" up -d --no-build --remove-orphans
  echo "rolled back to backend=${PREV_BACKEND:-unchanged} embedder=${PREV_EMBEDDER:-unchanged}"
  exit 0
fi

PREVIOUS=$(docker inspect --format '{{.Config.Image}}' goshop-backend 2>/dev/null || true)
PREV_EMBEDDER=$(docker inspect --format '{{.Config.Image}}' goshop-embedder 2>/dev/null || true)
if [ -n "$PREVIOUS" ]; then
  printf 'PREV_BACKEND=%q\nPREV_EMBEDDER=%q\n' "$PREVIOUS" "$PREV_EMBEDDER" > "$PREV_FILE"
fi

set_image GOSHOP_BACKEND_IMAGE "$REGISTRY/backend:$IMAGE_TAG"
set_image GOSHOP_EMBEDDER_IMAGE "$REGISTRY/embedder:$IMAGE_TAG"

# Pre-flight: ensure Docker network exists
docker network inspect goshop >/dev/null 2>&1 || docker network create goshop

# Pull first: if the registry is unreachable or the tag is missing, this aborts
# with the old containers still serving traffic. Retry transient GHCR timeouts.
for attempt in 1 2 3; do
  if docker compose "${COMPOSE_ARGS[@]}" pull backend embedder; then
    break
  fi
  if [ "$attempt" -eq 3 ]; then
    echo "::error::Failed to pull images after 3 attempts" >&2
    exit 1
  fi
  echo "Pull failed (attempt $attempt/3), retrying in 10s..." >&2
  sleep 10
done
docker compose "${COMPOSE_ARGS[@]}" up -d --no-build --remove-orphans

echo "waiting for goshop-backend to report healthy (start_period is 240s)..."
for _ in $(seq 1 84); do
  state=$(docker inspect --format '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' goshop-backend 2>/dev/null || echo missing)
  case "$state" in
  healthy)
    echo "deployed $IMAGE_TAG: goshop-backend reported healthy"
    # Secondary live probe verification
    if docker exec goshop-backend wget -qO- http://127.0.0.1:8080/healthz >/dev/null 2>&1; then
      echo "Live HTTP /healthz probe passed successfully"
    fi
    # Restart Caddy so it drops stale upstream connections to the old backend IP.
    docker compose "${COMPOSE_ARGS[@]}" restart caddy >/dev/null 2>&1 || true
    docker image prune -f --filter "until=168h" >/dev/null 2>&1 || true
    exit 0
    ;;
  unhealthy)
    echo "::error::goshop-backend is unhealthy! Showing last 100 log lines:" >&2
    docker logs goshop-backend --tail 100 >&2 || true
    break
    ;;
  *)
    sleep 5
    ;;
  esac
done

echo "::error::Deployment failed or timed out. Last 100 container log lines:" >&2
docker logs goshop-backend --tail 100 >&2 || true

if [ -n "$PREVIOUS" ] && [ "$PREVIOUS" != "$REGISTRY/backend:$IMAGE_TAG" ]; then
  echo "rolling back to $PREVIOUS" >&2
  set_image GOSHOP_BACKEND_IMAGE "$PREVIOUS"
  docker compose "${COMPOSE_ARGS[@]}" up -d --no-build backend || true
fi
exit 1
