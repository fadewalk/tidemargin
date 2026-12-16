# syntax=docker/dockerfile:1

# ---- web ----
FROM node:22-alpine AS web
WORKDIR /app/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --registry=https://registry.npmmirror.com
COPY web/ ./
RUN npm run build

# ---- go ----
FROM golang:1.22-alpine AS build
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
COPY --from=web /app/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /tidemargin ./cmd/tidemargin

# ---- runtime ----
FROM alpine:3.20
# Fixed uid/gid so Kubernetes runAsUser/fsGroup and bind mounts line up.
ARG UID=10001
ARG GID=10001
RUN addgroup -g ${GID} -S tidemargin \
    && adduser -u ${UID} -G tidemargin -S -D -H -s /sbin/nologin tidemargin \
    && mkdir -p /data \
    && chown ${UID}:${GID} /data \
    && apk add --no-cache ca-certificates tzdata
COPY --from=build /tidemargin /usr/local/bin/tidemargin
COPY capacity.example.yaml /app/capacity.example.yaml
RUN chmod 0644 /app/capacity.example.yaml
WORKDIR /app
ENV TIDEMARGIN_DB=/data/tidemargin.db
# Schedules ("snapshot at 02:00") follow the server clock. Without TZ a
# container runs in UTC and every cron hour is silently shifted.
ENV TZ=Asia/Shanghai
EXPOSE 8787
USER tidemargin
VOLUME ["/data"]
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget -q -O /dev/null http://127.0.0.1:8787/api/health || exit 1
ENTRYPOINT ["/usr/local/bin/tidemargin"]
