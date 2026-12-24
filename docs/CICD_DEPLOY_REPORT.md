# KASPIGOODS: подготовка CI/CD и production-деплоя

Дата: 2026-12-24. Репозиторий `almukhanbetov/kaspigoods`, ветка `main`, домен `catalog.qurylys-b2b.kz`, registry GHCR.

Статус:
* файлы созданы и проверены локально, коммит сделан;
* **push не выполнялся**, CI на GitHub ещё не запускался;
* production-деплой не выполнялся, на VPS ничего не изменено.

## 1. Что создано

| # | Файл | Назначение |
|---|---|---|
| 1 | `frontend/Dockerfile`, `frontend/.dockerignore` | Next.js standalone, `node:24-alpine`, пользователь `node`, HEALTHCHECK. Адрес API для rewrites задаётся build-arg `BACKEND_URL=http://api:8088` |
| 2 | `docker-compose.prod.yml` | postgres 17.11, `migrate`, `api`, `frontend`; лимиты памяти и CPU, read-only FS, `cap_drop: ALL`, `no-new-privileges`, ротация логов |
| 3 | `.github/workflows/ci.yml` | тесты Go с PostgreSQL 17, gofmt/vet; frontend typecheck/test/build; сборка образов; smoke-тест prod-compose; push в GHCR только из `main` |
| 4 | `.github/workflows/deploy.yml`, `.github/scripts/ssh-setup.sh` | только ручной запуск: `ssh-check` (по умолчанию), `status`, `deploy` (через environment `production`) |
| 5 | Healthchecks | postgres: `pg_isready`. api: новая подкоманда `/app/api healthcheck` → `/health/ready` (БД + версия схемы), в distroless нет curl. frontend: `fetch('/')` |
| 6 | Сервис `migrate` | Goose-миграции, встроенные в `importer migrate up`; одноразовый запуск, `api` ждёт `service_completed_successfully` |
| 7 | Тома и сети | `kaspigoods_prod_pgdata`; `kaspigoods_prod_db` (internal: без выхода наружу, только postgres+api); `kaspigoods_prod_web` |
| — | `deploy/remote/kaspigoods-remote.sh` | принудительная SSH-команда ключа деплоя: `check` / `status` / `deploy <sha40>` |
| — | `deploy/nginx/*.conf` | HTTP-конфигурация для выпуска сертификата и итоговая HTTPS-конфигурация поддомена (upstream `kaspigoods_*`) |
| — | `deploy/env.production.example`, `deploy/README.md` | шаблон `/opt/kaspigoods/.env` и инструкция одноразовой подготовки сервера |
| — | `.dockerignore` (корень) | раньше `COPY . .` мог унести в образ `.env`, `data/`, `frontend/node_modules`. Теперь в контексте только Go-код, миграции и seeds |

Образы:
* `ghcr.io/almukhanbetov/kaspigoods-backend:<git-sha>` и `:main` — api и importer;
* `ghcr.io/almukhanbetov/kaspigoods-frontend:<git-sha>` и `:main`.

Собственные образы публикуются только в GHCR. Из Docker Hub берутся только базовые образы `postgres:17.11` и `node:24-alpine`;
`golang` и `distroless` нужны только при сборке.

Изменения в коде:
* `cmd/api/main.go` — подкоманда `healthcheck`;
* `frontend/next.config.ts` — `output: "standalone"` включается только при `NEXT_OUTPUT=standalone`, его задаёт Dockerfile.
  Локальные `make ui-dev` и `make ui-start` не изменились.
* `Dockerfile` (backend) — OCI-метки (`org.opencontainers.image.source` связывает пакет GHCR с репозиторием), HEALTHCHECK, кэш сборки.

## 2. Соответствие Secrets и workflow

| Secret | Где используется | Проверка в `ssh-setup.sh` |
|---|---|---|
| `VPS_HOST` | `HostName` | не пустой |
| `VPS_PORT` | `Port` | число; для порта ≠ 22 запись в known_hosts ищется как `[host]:port` |
| `VPS_USER` | `User` | не пустой |
| `VPS_SSH_KEY` | `IdentityFile`, права 600, удаляется в конце job | валидный незашифрованный закрытый ключ (`ssh-keygen -y`) |
| `VPS_KNOWN_HOSTS` | `UserKnownHostsFile`, `StrictHostKeyChecking yes` | есть запись для `[VPS_HOST]:VPS_PORT`, иначе job падает с подсказкой |

Все пять Secrets используются в обоих job (`remote-readonly` и `deploy`). Имена в workflow совпадают с именами, которые вы назвали.

Как значения Secrets защищены от попадания в журналы:
* значения не выводятся;
* в лог попадает только отпечаток открытого ключа, это не секрет;
* GHCR-токен (`GITHUB_TOKEN`, действует только на время job) передаётся на сервер через stdin, а не в аргументах команды.

Сам GitHub я проверить не могу: на этой машине нет `gh` и токена GitHub. Список Secrets в настройках и запуски Actions
проверяются после push.

## 3. Аудит VPS (только чтение)

Подключение: `ssh -p 22122 qurylys@83.141.104.203`, строгая проверка ключа хоста по отдельному known_hosts в scratchpad.
`~/.ssh/known_hosts` на рабочей машине не изменялся. Выполнялись только команды чтения: `free`, `df`, `docker ps/ls`, `ss`,
чтение `/etc/nginx/sites-enabled`, `ssh-keygen -lf authorized_keys`. Ничего не останавливалось, не создавалось и не изменялось.

| Пункт | Результат |
|---|---|
| ОС | Ubuntu 24.04.5 LTS, x86_64, uptime 31 день, load 0.13 |
| CPU / RAM | **2 vCPU, 1,9 GiB RAM** (доступно ≈ 1,2 GiB), swap 2 GiB |
| Диск | 96 GB, свободно 87 GB; в Docker 3,3 GB неиспользуемых образов (не трогал) |
| Docker | 29.10.0, Compose v5.8.0; пользователь `qurylys` в группах `docker` и `sudo`, sudo требует пароль |
| Работает сейчас | compose-проект `qurylys` (`/opt/qurylys/compose.prod.yml`): `qurylys-web-1` (127.0.0.1:13000), `qurylys-api-1` (127.0.0.1:18080), оба healthy; сеть `qurylys_app` |
| Другие сервисы хоста | PostgreSQL 127.0.0.1:5432 и Redis 6379 (QURYLYS, системные), почта 25/143/587/993, rspamd 11332–11334, Nginx 80/443 |
| Порты KASPIGOODS | **13100 и 18100 свободны**. Пересечений с QURYLYS нет: наш PostgreSQL порт наружу не публикует |
| DNS | `catalog.qurylys-b2b.kz` → A `83.141.104.203` (тот же сервер), AAAA нет |
| Nginx | активен; сайты `qurylys-b2b.kz` (80→443), `mail.qurylys-b2b.kz`, `default`. **Для `catalog.qurylys-b2b.kz` server-блока нет**, сейчас его обслуживает `default_server` |
| TLS | certbot установлен, webroot `/var/www/letsencrypt`. **Сертификата для catalog нет** |
| `/opt/kaspigoods` | **отсутствует**, создать без sudo нельзя (`/opt` принадлежит root) |
| authorized_keys | 2 ключа: ваш личный (`almuko.m@…`) и `qurylys-gha-deploy` с `restrict,command="/opt/qurylys/bin/ssh-entry.sh"`. **Ключа для KASPIGOODS нет** |
| GHCR на сервере | `~/.docker/config.json` нет; скрипт деплоя логинится во временный `DOCKER_CONFIG` и удаляет его |

Ключи хоста (сверить с `VPS_KNOWN_HOSTS`):
* ED25519 `SHA256:Un+H9D39OWT5LXEp2QPuoB1Dk8b2LrDLwUCgbH6hhow`
* ECDSA `SHA256:0D6B8LCRsEJuUZqpk0SzWQ1PSPLAXQvAT53+wzJJoWI`
* RSA `SHA256:Zd3w+26gGiEx1CEw+i1dycJ7Z75ARtNtFwYIVq931/4`

Ключ хоста получен через `ssh-keyscan`, и раньше в доверенном known_hosts его не было. Поэтому эти отпечатки стоит один раз
сверить с самим сервером: `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub` в консоли хостинга.

Проверка локальных ключей (только `echo`):
* `kaspigoods_deploy`, `kaspigoods_deploy_v2`, `github_actions_deploy` → **Permission denied**;
* `qurylys-gha-deploy` → принудительная команда QURYLYS, больше не использовался;
* `id_ed25519` (личный) → shell; аудит выполнен через него.

### Ресурсы

Лимиты стека KASPIGOODS:

| Сервис | Лимит памяти | Лимит CPU |
|---|---|---|
| postgres | 448 MiB | 1.0 |
| api | 192 MiB | 1.0 |
| frontend | 320 MiB | 1.0 |
| migrate | 128 MiB, только на время деплоя | — |
| **Итого максимум** | **≈ 960 MiB** | — |

В простое стек занял около 100 MiB: frontend 44 MiB, postgres 51 MiB, api 5 MiB. Настройки PostgreSQL уменьшены по сравнению с dev:
`shared_buffers=96MB`, `max_connections=40`, без `pg_stat_statements`.
**Риск:** при пиковой нагрузке на обоих проектах 2 GiB RAM — впритык. Если появятся OOM, нужно увеличить RAM VPS.

## 4. Блокеры до первого `ssh-check` из GitHub Actions

1. **В `authorized_keys` нет ключа из `VPS_SSH_KEY`.** Сейчас проверка из Actions завершится `Permission denied (publickey)`.
   Если в Secret записан `kaspigoods_deploy_v2`, нужно добавить его открытый ключ
   (`SHA256:PRm7hHTEqBMWTnRRVNa9dKrBUey8ZHA4UoIjIe8dBoU`) с ограничением
   `restrict,command="/opt/kaspigoods/bin/kaspigoods-remote.sh"`.
2. **Нет `/opt/kaspigoods`, скрипта и `.env`** — нужен sudo (deploy/README.md, шаг 1). Без скрипта принудительная команда не выполнится.
3. **Nginx и сертификат для `catalog.qurylys-b2b.kz`** нужны для деплоя, но не для `ssh-check` (шаг 3).
4. В GitHub нужно создать environment `production` с обязательным подтверждением (вами).

Сам я эти шаги не выполнял. Они требуют sudo и меняют доступ к серверу, где работает QURYLYS.

## 5. Локальное тестирование

| Проверка | Результат |
|---|---|
| `gofmt`, `go vet ./...` | OK |
| `go test -count=1 ./...` (включая интеграционные с PostgreSQL) | OK (tests 51,5 s) |
| frontend `tsc --noEmit`, `npm test` | OK, 9/9 |
| `docker build` backend | OK, 75,7 MB; в образе только `/app/api` и `/app/importer` |
| `docker build` frontend | OK, 297 MB; rewrites → `http://api:8088`, `.env` в образе нет |
| `docker compose -f docker-compose.prod.yml config` | OK |
| `up -d --wait` (отдельный проект `kgprodlocal`, тома `kglocal_*`, порты 23100/28100) | все сервисы healthy, `migrate` Exited 0, schema_version 17 |
| HTTP | `/health/ready`, `/`, `/admin`, `/catalog`, `/search`, `/api/v1/categories`, `/api/v1/storefront/categories` → 200 |
| Изоляция | postgres только в internal-сети; root FS read-only; `cap_drop ALL`; `no-new-privileges`; пользователь не root |
| `kaspigoods-remote.sh` | `check`/`status` OK; первый деплой; повторный с другим тегом (бэкап `pg_dump` 660K, `previous_tag`, очистка образов); деплой несуществующего тега → ошибка и **откат на предыдущий тег**, контейнеры healthy; отказы: чужая команда, `deploy abc`, лишние аргументы, `deploy *` (glob не раскрывается), деплой без токена |
| `ssh-setup.sh` (подменённый HOME, одноразовый ключ) | конфиг с `StrictHostKeyChecking yes`, права 600/700; known_hosts без `[host]:port` → понятная ошибка; пустой Secret → ошибка |
| actionlint 1.7.12 | OK (подсказка SC2029 подавлена: подстановка на клиенте намеренная) |
| shellcheck (warning+) | OK |

Тестовые стеки и тома удалены. Dev-стек `kaspigoods` и его база данных не затрагивались.
Локальные compose-проекты QURYLYS тоже не затрагивались.

## 6. План после push (по вашему разрешению)

1. Push в `main` → CI: тесты, образы, smoke-тест, публикация в GHCR. Проверить пакеты в GitHub → Packages.
2. Выполнить подготовку сервера по deploy/README.md, шаги 1–2.
3. Actions → Deploy → `ssh-check`: ожидается строка `check: OK`, `app dir: present`, порты 13100/18100 `free`.
4. Шаг 3 README (Nginx и TLS).
5. Только после вашего подтверждения: Deploy → `deploy` с SHA из CI, с одобрением в environment `production`.
6. Наполнение production-БД (справочники, демо-данные или реальный импорт) — отдельное решение. Сейчас production-база будет пустой: применяются только миграции.
