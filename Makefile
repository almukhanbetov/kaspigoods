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
        fetch-google classifier-google kaspi-categories kaspi-attributes classifier-stats

help: ## список целей
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN{FS=":.*?## "}{printf "  %-18s %s\n",$$1,$$2}'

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
