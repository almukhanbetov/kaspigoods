#!/usr/bin/env bash
# KASPIGOODS — точка входа SSH для GitHub Actions (принудительная команда ключа деплоя).
#
# Установка (один раз, администратор VPS, см. deploy/README.md):
#   sudo install -o root -g root -m 0755 kaspigoods-remote.sh /opt/kaspigoods/bin/kaspigoods-remote.sh
#   ~/.ssh/authorized_keys:
#     restrict,command="/opt/kaspigoods/bin/kaspigoods-remote.sh" ssh-ed25519 AAAA... kaspigoods-gha-deploy
#
# Разрешённые команды (SSH_ORIGINAL_COMMAND):
#   check                 только чтение: окружение сервера, ресурсы, порты, состояние стека KASPIGOODS
#   status                только чтение: контейнеры KASPIGOODS и их health
#   deploy <git-sha40>    выкатка образов GHCR с этим тегом; токен чтения GHCR — первой строкой stdin
#
# Скрипт работает только с compose-проектом "kaspigoods" и каталогом /opt/kaspigoods.
# Он не вызывает docker system/volume/network prune, docker compose down и не трогает другие проекты (QURYLYS).

set -Eeuo pipefail
umask 077

APP_DIR="${KG_APP_DIR:-/opt/kaspigoods}"
COMPOSE_FILE="$APP_DIR/docker-compose.prod.yml"
ENV_FILE="$APP_DIR/.env"
STATE_DIR="$APP_DIR/state"
BACKUP_DIR="$APP_DIR/backups"
# KG_APP_DIR / KG_PROJECT / KG_SKIP_PULL — только для локального теста скрипта.
# Через SSH их задать нельзя: ключ с "restrict" не принимает переменные окружения клиента.
PROJECT="${KG_PROJECT:-kaspigoods}"
IMAGES=(ghcr.io/almukhanbetov/kaspigoods-backend ghcr.io/almukhanbetov/kaspigoods-frontend)
KEEP_BACKUPS=7

env_value() { [[ -r $ENV_FILE ]] && sed -n "s/^$1=//p" "$ENV_FILE" | tail -n 1; }
WEB_PORT="$(env_value KG_WEB_PORT || true)"; WEB_PORT="${WEB_PORT:-13100}"
API_PORT="$(env_value KG_API_PORT || true)"; API_PORT="${API_PORT:-18100}"

log() { printf '[kaspigoods] %s\n' "$*"; }
die() { printf '[kaspigoods] ERROR: %s\n' "$*" >&2; exit 1; }

compose() {
  docker compose -p "$PROJECT" -f "$COMPOSE_FILE" --env-file "$ENV_FILE" "$@"
}

# Команда: из SSH_ORIGINAL_COMMAND (принудительная команда) или из аргументов (ручной запуск).
raw="${SSH_ORIGINAL_COMMAND:-$*}"
set -f  # без glob-подстановки при разборе команды
read -r -a words <<< "$raw"
set +f
action="${words[0]:-}"
arg="${words[1]:-}"
[[ ${#words[@]} -le 2 ]] || die "too many arguments"

port_state() {
  if ss -ltnH "sport = :$1" 2>/dev/null | grep -q .; then echo "in use"; else echo "free"; fi
}

cmd_check() {
  log "host: $(hostname) | $(. /etc/os-release && echo "$PRETTY_NAME") | $(uname -m)"
  log "user: $(id -un) groups: $(id -Gn)"
  log "uptime: $(uptime -p) | load: $(cut -d' ' -f1-3 /proc/loadavg)"
  log "cpu: $(nproc) | memory: $(free -m | awk '/^Mem:/{print "total "$2" MiB, available "$7" MiB"}') | swap: $(free -m | awk '/^Swap:/{print $2" MiB"}')"
  log "disk /: $(df -h / | awk 'NR==2{print $4" free of "$2" ("$5" used)"}')"
  log "docker: $(docker version --format '{{.Server.Version}}' 2>/dev/null || echo unavailable) | compose: $(docker compose version --short 2>/dev/null || echo unavailable)"
  log "app dir: $( [[ -d $APP_DIR ]] && echo present || echo MISSING )"
  log "compose file: $( [[ -r $COMPOSE_FILE ]] && echo present || echo MISSING )"
  log "env file: $( [[ -r $ENV_FILE ]] && echo "present (mode $(stat -c %a "$ENV_FILE"))" || echo MISSING )"
  log "state dir writable: $( [[ -w $STATE_DIR ]] && echo yes || echo NO )"
  log "current tag: $(cat "$STATE_DIR/current_tag" 2>/dev/null || echo none)"
  if docker ps -q --filter "label=com.docker.compose.project=$PROJECT" | grep -q .; then
    log "port $WEB_PORT (frontend): used by kaspigoods | port $API_PORT (api): used by kaspigoods"
  else
    log "port $WEB_PORT (frontend): $(port_state "$WEB_PORT") | port $API_PORT (api): $(port_state "$API_PORT")"
  fi
  log "kaspigoods containers: $(docker ps --filter "label=com.docker.compose.project=$PROJECT" --format '{{.Names}}={{.Status}}' | paste -sd' ' - || true)"
  log "other compose projects (not touched): $(docker compose ls --format json 2>/dev/null | grep -o '"Name":"[^"]*"' | cut -d'"' -f4 | grep -vx "$PROJECT" | paste -sd' ' - || true)"
  log "check: OK"
}

cmd_status() {
  [[ -r $COMPOSE_FILE && -r $ENV_FILE ]] || die "stack is not installed in $APP_DIR"
  local tag; tag="$(cat "$STATE_DIR/current_tag" 2>/dev/null || true)"
  [[ -n $tag ]] || { log "not deployed yet"; return 0; }
  KG_IMAGE_TAG="$tag" compose ps --format 'table {{.Service}}\t{{.Status}}'
  for url in "http://127.0.0.1:$API_PORT/health/ready" "http://127.0.0.1:$WEB_PORT/"; do
    log "$url -> $(curl -s -o /dev/null -w '%{http_code}' --max-time 5 "$url" || echo fail)"
  done
}

backup_db() {
  # Резервная копия перед миграциями (только если база уже работает).
  if ! KG_IMAGE_TAG="$1" compose ps --status running --services 2>/dev/null | grep -qx postgres; then
    log "backup: database not running yet, skipped"
    return 0
  fi
  mkdir -p "$BACKUP_DIR"
  local file; file="$BACKUP_DIR/pre-deploy-$(date -u +%Y%m%dT%H%M%SZ).dump"
  KG_IMAGE_TAG="$1" compose exec -T postgres sh -c 'pg_dump -U "$POSTGRES_USER" -d "$POSTGRES_DB" -Fc' > "$file"
  log "backup: $(basename "$file") ($(du -h "$file" | cut -f1))"
  ls -1t "$BACKUP_DIR"/pre-deploy-*.dump 2>/dev/null | tail -n +$((KEEP_BACKUPS + 1)) | xargs -r rm -f --
}

prune_own_images() {
  # Удаляются только старые образы KASPIGOODS, кроме текущего и предыдущего тега.
  local keep=("$@") img ref tag
  for img in "${IMAGES[@]}"; do
    docker image ls "$img" --format '{{.Repository}}:{{.Tag}}' | while read -r ref; do
      tag="${ref##*:}"
      [[ " ${keep[*]} " == *" $tag "* ]] && continue
      docker image rm "$ref" >/dev/null 2>&1 && log "removed old image $ref" || true
    done
  done
}

cmd_deploy() {
  local tag="$arg"
  [[ $tag =~ ^[0-9a-f]{40}$ ]] || die "deploy expects a 40-character git SHA"
  [[ -r $COMPOSE_FILE ]] || die "missing $COMPOSE_FILE"
  [[ -r $ENV_FILE ]] || die "missing $ENV_FILE"
  mkdir -p "$STATE_DIR"

  exec 9>"$STATE_DIR/deploy.lock"
  flock -n 9 || die "another deploy is running"

  local token=""
  IFS= read -r -t 10 token || true
  [[ -n $token || ${KG_SKIP_PULL:-} == 1 ]] || die "GHCR token expected on stdin"

  local prev; prev="$(cat "$STATE_DIR/current_tag" 2>/dev/null || true)"
  log "deploy $tag (previous: ${prev:-none})"

  if [[ ${KG_SKIP_PULL:-} == 1 ]]; then
    log "pull skipped (KG_SKIP_PULL=1, local test)"
  else
  # Временная конфигурация Docker: токен GHCR не остаётся на сервере и не затрагивает чужие логины.
  local dcfg; dcfg="$(mktemp -d)"
  trap 'docker --config "$dcfg" logout ghcr.io >/dev/null 2>&1 || true; rm -rf "$dcfg"' EXIT
  printf '%s' "$token" | docker --config "$dcfg" login ghcr.io -u kaspigoods-deploy --password-stdin >/dev/null
  unset token
  DOCKER_CONFIG="$dcfg" KG_IMAGE_TAG="$tag" compose pull --quiet
  docker --config "$dcfg" logout ghcr.io >/dev/null 2>&1 || true
  rm -rf "$dcfg"; trap - EXIT
  log "images pulled"
  fi

  backup_db "${prev:-$tag}"

  if KG_IMAGE_TAG="$tag" compose up -d --remove-orphans --wait --wait-timeout 300; then
    printf '%s\n' "$tag" > "$STATE_DIR/current_tag.tmp" && mv "$STATE_DIR/current_tag.tmp" "$STATE_DIR/current_tag"
    [[ -n $prev && $prev != "$tag" ]] && printf '%s\n' "$prev" > "$STATE_DIR/previous_tag"
    printf '%s %s\n' "$(date -u +%FT%TZ)" "$tag" >> "$STATE_DIR/deploy.log"
    local mig; mig="$(KG_IMAGE_TAG="$tag" compose logs --no-log-prefix migrate 2>/dev/null | grep -E 'OK|up ' | tail -n 3 | paste -sd' ' - || true)"
    log "migrations: ${mig:-no new migrations}"
    prune_own_images "$tag" "$prev"
    cmd_status
    log "deploy: OK"
  else
    log "deploy failed; recent logs:"
    KG_IMAGE_TAG="$tag" compose logs --tail 40 migrate api frontend 2>&1 | tail -n 80 || true
    if [[ -n $prev && $prev != "$tag" ]]; then
      log "rolling back application containers to $prev (database schema is not reverted)"
      KG_IMAGE_TAG="$prev" compose up -d --wait --wait-timeout 300 api frontend || log "rollback failed"
    fi
    die "deploy of $tag failed"
  fi
}

case "$action" in
  check)  cmd_check ;;
  status) cmd_status ;;
  deploy) cmd_deploy ;;
  *) die "allowed commands: check | status | deploy <git-sha>" ;;
esac
