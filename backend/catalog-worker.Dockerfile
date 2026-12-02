FROM golang:1.26.7-alpine AS build-stage

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -buildvcs=false -ldflags='-w -s' \
    -o /catalog-worker ./cmd/catalog-worker

FROM debian:bookworm-slim

RUN apt-get update \
    && apt-get install -y --no-install-recommends chromium chromium-sandbox xvfb xauth tini ca-certificates libvips-tools \
    && rm -rf /var/lib/apt/lists/* \
    && useradd --uid 65532 --create-home nonroot \
    && install -d -m 0700 -o 65532 -g 65532 /home/nonroot/.cache/cardstack

COPY --from=build-stage /catalog-worker /catalog-worker
COPY --chmod=755 catalog-worker-entrypoint.sh /catalog-worker-entrypoint.sh

ENV HOME=/home/nonroot
USER nonroot:nonroot

ENTRYPOINT ["tini", "--", "/catalog-worker-entrypoint.sh"]
