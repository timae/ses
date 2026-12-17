# syntax=docker/dockerfile:1

# fleet-server: the ses team coordinator. Builds from the repository root:
#
#   docker build -f cmd/fleet-server/Dockerfile .
#
# On Deploio, pass --dockerfile-path=cmd/fleet-server/Dockerfile (the build
# context defaults to the repository root). The server listens on
# 0.0.0.0:$PORT and uses the PostgreSQL service Deploio injects as
# NINE_PG*_<REF>_DSN; see "Self-hosting the fleet coordinator" in README.md.

FROM golang:1.25-alpine AS build
WORKDIR /src

# Cache modules separately from source.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd ./cmd
COPY internal ./internal

# Pure Go (pgx, modernc sqlite): a static binary, no CGo.
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" \
      -o /out/fleet-server ./cmd/fleet-server \
 && mkdir -p /out/data

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=build /out/fleet-server /usr/local/bin/fleet-server
# Writable by the nonroot user, for local runs with a volume and FLEET_DB=/data/fleet.db.
# Deploio has no persistent disk: use PostgreSQL there.
COPY --from=build --chown=65532:65532 /out/data /data

USER 65532:65532
# Deploio sets PORT itself; this default matches EXPOSE for docker run.
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/fleet-server"]
