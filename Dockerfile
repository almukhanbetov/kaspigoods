# syntax=docker/dockerfile:1
# Backend KASPIGOODS: cmd/api (REST API) и cmd/importer (миграции Goose, seeds, импорт).
# Миграции и seeds встроены в бинарники (embed), отдельные файлы в рантайме не нужны.
FROM golang:1.26.8-alpine AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG VERSION=dev
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/api ./cmd/api \
 && go build -trimpath -ldflags "-s -w" -o /out/importer ./cmd/importer

FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSION=dev
LABEL org.opencontainers.image.source="https://github.com/almukhanbetov/kaspigoods" \
      org.opencontainers.image.title="kaspigoods-backend" \
      org.opencontainers.image.description="KASPIGOODS catalog API and importer (Goose migrations)" \
      org.opencontainers.image.version="${VERSION}"
WORKDIR /app
COPY --from=build /out/api /out/importer /app/
USER nonroot:nonroot
ENV HTTP_ADDR=:8088
EXPOSE 8088
HEALTHCHECK --interval=15s --timeout=5s --start-period=20s --retries=5 CMD ["/app/api", "healthcheck"]
ENTRYPOINT ["/app/api"]
