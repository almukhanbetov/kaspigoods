# KASPIGOODS
SHELL := /bin/bash
-include .env
export

DATABASE_URL ?= postgres://kaspigoods:kaspigoods@localhost:55432/kaspigoods?sslmode=disable
KG_TEST_DATABASE_URL ?= postgres://kaspigoods:kaspigoods@localhost:55432/postgres?sslmode=disable
GO ?= go
IMPORTER := $(GO) run ./cmd/importer

.PHONY: help up down db-shell logs build test test-unit test-integration vet fmt \
        migrate-up migrate-down migrate-redo migrate-reset migrate-status migrate-cycle \
        seed seed-reference seed-demo check stats dict reset-db api docker-build \
        fetch-google classifier-google kaspi-categories kaspi-attributes classifier-stats \
        core-attributes core-synonyms kaspi-load-attributes demo-supplier mt-dry-run \
        products-template products-dry-run \
        ui-install ui-dev ui-build ui-start ui-test ui-e2e ui-token admin-create

help: ## список целей
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-18s %s\n",$$1,$$2}'

up: ## запустить PostgreSQL 17
	docker compose up -d postgres
	@for i in $$(seq 1 60); do \
	  [ "$$(docker inspect -f '{{.State.Health.Status}}' $$(docker compose ps -q postgres))" = healthy ] && break; sleep 1; done
	@echo "PostgreSQL ready on port $${POSTGRES_HOST_PORT:-55432}"

down: ## остановить контейнеры (данные сохраняются)
	docker compose down

db-shell: ## psql в контейнере
	docker compose exec postgres psql -U $${POSTGRES_USER:-kaspigoods} -d $${POSTGRES_DB:-kaspigoods}

logs:
	docker compose logs -f postgres

build: ## собрать бинарники в ./bin
	$(GO) build -o bin/api ./cmd/api
	$(GO) build -o bin/importer ./cmd/importer

migrate-up: ## применить все миграции
	$(IMPORTER) migrate up
migrate-down: ## откатить последнюю миграцию
	$(IMPORTER) migrate down
migrate-redo: ## откатить и снова применить последнюю
	$(IMPORTER) migrate redo
migrate-reset: ## откатить все миграции
	$(IMPORTER) migrate reset
migrate-status:
	$(IMPORTER) migrate status
migrate-cycle: ## полный цикл up → reset → up
	$(IMPORTER) migrate up && $(IMPORTER) migrate reset && $(IMPORTER) migrate up

seed: ## справочники + демо-каталог (идемпотентно)
	$(IMPORTER) seed all
seed-reference:
	$(IMPORTER) seed reference
seed-demo:
	$(IMPORTER) seed reference demo

check: ## проверки целостности
	$(IMPORTER) check
stats: ## статистика по источникам
	$(IMPORTER) stats

reset-db: ## пересоздать схему: reset + up + seed
	$(IMPORTER) migrate reset && $(IMPORTER) migrate up && $(IMPORTER) seed all

# --- STAGE 03: классификатор ---
fetch-google: ## скачать Google Product Taxonomy (ru, en) в data/raw/google_taxonomy
	./scripts/fetch_google_taxonomy.sh

classifier-google: ## импорт Google Product Taxonomy: полная выгрузка, сопоставление, принятие (неподтверждённые)
	$(IMPORTER) categories import --source google_product_taxonomy --format google --full --match --adopt \
	  data/raw/google_taxonomy/taxonomy-with-ids.ru-RU.txt data/raw/google_taxonomy/taxonomy-with-ids.en-US.txt

kaspi-categories: ## категории Kaspi (API при KASPI_API_TOKEN, иначе демо-фикстуры) + сопоставление
	$(IMPORTER) kaspi categories --match

kaspi-attributes: ## характеристики и значения Kaspi в raw_import_records (подготовка STAGE 04)
	$(IMPORTER) kaspi attributes --values

classifier-stats: ## покрытие классификатора: классы данных, переводы, очередь сопоставлений
	$(IMPORTER) categories stats

core-attributes: ## базовый редакционный набор характеристик KASPIGOODS (НЕ Kaspi) + kk-черновики (machine, unreviewed)
	$(IMPORTER) attributes import --source kaspigoods_core --match --adopt data/catalog/core_attributes.json
	$(IMPORTER) translations import --entity attribute --locale kk --method machine --provider kaspigoods-editorial-draft data/catalog/core_translations_kk_attributes.csv
	$(IMPORTER) translations import --entity group --locale kk --method machine --provider kaspigoods-editorial-draft data/catalog/core_translations_kk_groups.csv
	$(IMPORTER) translations import --entity option --locale kk --method machine --provider kaspigoods-editorial-draft data/catalog/core_translations_kk_options.csv

core-synonyms: ## редакционный справочник синонимов категорий ru/kk/en (unreviewed)
	$(IMPORTER) synonyms import --source kaspigoods_core data/catalog/category_synonyms.csv

kaspi-load-attributes: ## сохранённые ответы Kaspi → внешние характеристики, сопоставление (без запросов к Kaspi)
	$(IMPORTER) kaspi load-attributes --match

demo-supplier: ## ДЕМО: характеристики вымышленного поставщика для показа сопоставления
	$(IMPORTER) attributes import --source demo_supplier --create-source --source-name "DEMO — поставщик (вымышленный)" --demo --match data/catalog/demo/supplier_attributes.json
	$(IMPORTER) synonyms import --source demo_supplier data/catalog/demo/attribute_synonyms.csv
	$(IMPORTER) attributes match --source demo_supplier

mt-dry-run: ## сколько переводов на казахский не хватает (без обращения к провайдеру)
	$(IMPORTER) translations machine --dry-run --to kk

# --- STAGE 05: товары из Excel (docs/PRODUCT_EXCEL_IMPORT.md) ---
products-template: ## пересоздать шаблон XLSX с вымышленными товарами
	$(IMPORTER) products template docs/templates/products-import-template.xlsx

products-dry-run: ## проверить файл поставщика без записи: make products-dry-run FILE=… SELLER=код
	$(IMPORTER) products import --source didar --create-source --source-name DIDAR --seller "$(SELLER)" "$(FILE)"

dict: ## сгенерировать docs/DATA_DICTIONARY.md из БД
	./scripts/gen_data_dictionary.sh > docs/DATA_DICTIONARY.md

test: vet test-unit test-integration ## все тесты

test-unit:
	$(GO) test ./internal/...

test-integration: ## интеграционные тесты на временных БД (нужен make up)
	$(GO) test -count=1 -p 1 -v ./tests/...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal tests migrations seeds

api: ## запустить API локально
	$(GO) run ./cmd/api

docker-build:
	docker compose build

# --- STAGE 04C: интерфейс управления каталогом (frontend/) ---
UI_PORT ?= 3001
UI_BACKEND_URL ?= http://127.0.0.1:18088

ui-install: ## установить зависимости frontend
	cd frontend && npm ci

ui-dev: ## frontend в режиме разработки (http://127.0.0.1:$(UI_PORT))
	cd frontend && BACKEND_URL=$(UI_BACKEND_URL) npx next dev -H 127.0.0.1 -p $(UI_PORT)

ui-build: ## сборка frontend (typecheck + next build)
	cd frontend && npm run typecheck && npx next build

ui-start: ## запуск собранного frontend
	cd frontend && BACKEND_URL=$(UI_BACKEND_URL) node node_modules/next/dist/bin/next start -H 127.0.0.1 -p $(UI_PORT)

ui-test: ## unit-тесты frontend
	cd frontend && npm test

ui-e2e: ## браузерные e2e-тесты (нужны запущенные API и UI; KG_UI_LOGIN, KG_UI_PASSWORD, KG_UI_TOKEN)
	cd frontend && KG_UI_URL=http://127.0.0.1:$(UI_PORT) npm run test:e2e

admin-create: ## создать учётную запись для /admin, пароль спросит терминал: make admin-create LOGIN=… [ROLE=admin|operator|viewer] [NAME=…]
	$(IMPORTER) users create --login "$(LOGIN)" --role "$(or $(ROLE),admin)" --name "$(NAME)"

ui-token: ## выпустить API-токен роли admin для интеграций и e2e-тестов (показывается один раз)
	$(IMPORTER) clients create --name ui-admin-$$(date +%s) --role admin --expires 2160h
