# KASPIGOODS — production на VPS (catalog.qurylys-b2b.kz)

Сервер общий с QURYLYS. KASPIGOODS работает в своём compose-проекте `kaspigoods`. У него свой PostgreSQL в контейнере,
том `kaspigoods_prod_pgdata`, сети `kaspigoods_prod_db` (internal) и `kaspigoods_prod_web`.
Приложения слушают только loopback (`127.0.0.1:13100` frontend, `127.0.0.1:18100` API).
Существующие сервисы QURYLYS, их база, Nginx-сайты и каталог `/opt/qurylys` не изменяются.

| Файл | Где на сервере | Владелец / права |
|---|---|---|
| `docker-compose.prod.yml` | `/opt/kaspigoods/docker-compose.prod.yml` | root:root 644 |
| `deploy/remote/kaspigoods-remote.sh` | `/opt/kaspigoods/bin/kaspigoods-remote.sh` | root:root 755 |
| `deploy/env.production.example` → заполненный | `/opt/kaspigoods/.env` | qurylys:qurylys 600 |
| — | `/opt/kaspigoods/state`, `/opt/kaspigoods/backups` | qurylys:qurylys 700 |
| `deploy/nginx/*.conf` | `/etc/nginx/sites-available/catalog.qurylys-b2b.kz.conf` | root |

Compose-файл и скрипт принадлежат root. Ключ деплоя (пользователь `qurylys`) не может их изменить.
Ключ ограничен принудительной командой: через него доступны только `check`, `status` и `deploy <sha>`.

## Одноразовая подготовка (администратор, нужен sudo)

### 1. Каталог и файлы

С рабочей машины, из корня репозитория:

```bash
scp -P 22122 docker-compose.prod.yml deploy/remote/kaspigoods-remote.sh deploy/env.production.example \
    deploy/nginx/catalog.qurylys-b2b.kz.http.conf deploy/nginx/catalog.qurylys-b2b.kz.conf \
    qurylys@83.141.104.203:/tmp/
```

На сервере:

```bash
sudo install -d -o root -g qurylys -m 0750 /opt/kaspigoods
sudo install -d -o root -g root    -m 0755 /opt/kaspigoods/bin
sudo install -d -o qurylys -g qurylys -m 0700 /opt/kaspigoods/state /opt/kaspigoods/backups
sudo install -o root -g root -m 0644 /tmp/docker-compose.prod.yml   /opt/kaspigoods/docker-compose.prod.yml
sudo install -o root -g root -m 0755 /tmp/kaspigoods-remote.sh      /opt/kaspigoods/bin/kaspigoods-remote.sh
# .env: файл создаёт root (каталог не доступен qurylys на запись), владелец — qurylys, права 600
sudo install -o qurylys -g qurylys -m 0600 /dev/null /opt/kaspigoods/.env
# заполнение случайными значениями (запись в существующий файл; значения на экран не выводятся)
sed -e "s/^POSTGRES_PASSWORD=.*/POSTGRES_PASSWORD=$(openssl rand -hex 32)/" \
    -e "s/^ADMIN_BOOTSTRAP_TOKEN=.*/ADMIN_BOOTSTRAP_TOKEN=$(openssl rand -hex 32)/" \
    /tmp/env.production.example > /opt/kaspigoods/.env
/opt/kaspigoods/bin/kaspigoods-remote.sh check
```

### 2. Ключ GitHub Actions (Secret `VPS_SSH_KEY`)

Открытый ключ той пары, чей закрытый ключ записан в `VPS_SSH_KEY`, добавляется **одной строкой** в
`/home/qurylys/.ssh/authorized_keys`:

```
restrict,command="/opt/kaspigoods/bin/kaspigoods-remote.sh" ssh-ed25519 AAAA... kaspigoods-gha-deploy
```

Нельзя использовать для KASPIGOODS ключ `qurylys-gha-deploy`: он закреплён за скриптом QURYLYS.
Проверка с рабочей машины (вместо shell выполнится `check`):

```bash
ssh -i <закрытый ключ из VPS_SSH_KEY> -p 22122 qurylys@83.141.104.203 check
```

### 3. Nginx и сертификат

```bash
sudo cp /tmp/catalog.qurylys-b2b.kz.http.conf /etc/nginx/sites-available/catalog.qurylys-b2b.kz.conf
sudo ln -s ../sites-available/catalog.qurylys-b2b.kz.conf /etc/nginx/sites-enabled/catalog.qurylys-b2b.kz.conf
sudo nginx -t && sudo systemctl reload nginx
sudo certbot certonly --webroot -w /var/www/letsencrypt -d catalog.qurylys-b2b.kz
sudo cp /tmp/catalog.qurylys-b2b.kz.conf /etc/nginx/sites-available/catalog.qurylys-b2b.kz.conf
sudo nginx -t && sudo systemctl reload nginx
```

`reload` не прерывает работу существующих сайтов. Если `nginx -t` сообщает об ошибке, reload не выполнять.

### 4. GitHub

* Settings → Environments → `production`: Required reviewers (вы) и Deployment branches: `main`.
* Secrets: `VPS_HOST`, `VPS_PORT` (22122), `VPS_USER` (qurylys), `VPS_SSH_KEY`, `VPS_KNOWN_HOSTS`.
  `VPS_KNOWN_HOSTS` хранит записи вида `[83.141.104.203]:22122 ssh-ed25519 ...` (`ssh-keyscan -p 22122 83.141.104.203`).
  Отпечатки ключей сервера (сверить через консоль хостинга или с уже доверенной сессии: `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`):
  * ED25519 `SHA256:Un+H9D39OWT5LXEp2QPuoB1Dk8b2LrDLwUCgbH6hhow`
  * ECDSA `SHA256:0D6B8LCRsEJuUZqpk0SzWQ1PSPLAXQvAT53+wzJJoWI`
  * RSA `SHA256:Zd3w+26gGiEx1CEw+i1dycJ7Z75ARtNtFwYIVq931/4`
* GHCR: образы публикует CI (`GITHUB_TOKEN`, `packages: write`). Метка `org.opencontainers.image.source`
  связывает пакеты с репозиторием, поэтому job деплоя читает их своим `GITHUB_TOKEN`.
  Долгоживущий токен на сервере не хранится.

## Работа

* **CI** (`.github/workflows/ci.yml`): push/PR в `main` → тесты Go (PostgreSQL 17), typecheck + тесты + build frontend,
  сборка образов, smoke-тест `docker-compose.prod.yml`. Только при push в `main` следует публикация
  `ghcr.io/almukhanbetov/kaspigoods-{backend,frontend}:<sha>` и `:main`.
* **Deploy** (`.github/workflows/deploy.yml`, только вручную):
  * `ssh-check` — проверка SSH и сервера, только чтение;
  * `status` — состояние контейнеров;
  * `deploy` — выкатка `image_tag`, после одобрения в environment `production`.
* Порядок `deploy` на сервере:
  1. `pull` (временный логин GHCR, после него logout);
  2. `pg_dump` в `/opt/kaspigoods/backups`, хранятся 7 последних копий;
  3. `migrate` (Goose, `importer migrate up`);
  4. `api` → `frontend`, `up --wait` ждёт состояния healthy.

  При ошибке приложения откатываются на предыдущий тег. Схема БД при откате не возвращается.
* Скрипт никогда не выполняет `docker compose down`, `docker system/volume/network prune`. Удаляет он только старые образы
  `kaspigoods-*`, оставляя текущий и предыдущий тег.

Ручные операции на сервере (под shell-ключом администратора):

```bash
cd /opt/kaspigoods
/opt/kaspigoods/bin/kaspigoods-remote.sh status
KG_IMAGE_TAG=$(cat state/current_tag) docker compose -p kaspigoods -f docker-compose.prod.yml --env-file .env logs --tail 100 api
# первичное наполнение справочниками (по решению владельца данных):
KG_IMAGE_TAG=$(cat state/current_tag) docker compose -p kaspigoods -f docker-compose.prod.yml --env-file .env run --rm --entrypoint /app/importer migrate seed reference
```

### Учётные записи /admin (STAGE 06)

Готового администратора и пароля по умолчанию нет. Пароль команда спрашивает в терминале и не показывает; передать его
аргументом, переменной или через pipe нельзя.

```bash
cd /opt/kaspigoods
kg() { KG_IMAGE_TAG=$(cat state/current_tag) docker compose -p kaspigoods -f docker-compose.prod.yml --env-file .env \
       run --rm --no-deps --entrypoint /app/importer migrate "$@"; }
kg users create --login ЛОГИН --role admin --name "Имя"
kg users list
kg users set-password --login ЛОГИН      # новый пароль, все сессии завершаются
kg users disable --login ЛОГИН           # закрыть доступ, все сессии завершаются
kg users events --limit 50               # журнал входов
```
