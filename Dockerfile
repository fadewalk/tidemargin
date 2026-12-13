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
WORKDIR /app
COPY go.mod go.sum ./
COPY cmd ./cmd
COPY internal ./internal
COPY web ./web
COPY --from=web /app/web/dist ./web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /tidemargin ./cmd/tidemargin

# ---- runtime ----
FROM alpine:3.20
RUN addgroup -S tidemargin \
    && adduser -S -G tidemargin tidemargin \
    && mkdir -p /data \
    && chown tidemargin:tidemargin /data \
    && apk add --no-cache ca-certificates
COPY --from=build /tidemargin /usr/local/bin/tidemargin
COPY capacity.example.yaml /app/capacity.example.yaml
WORKDIR /app
ENV TIDEMARGIN_DB=/data/tidemargin.db
EXPOSE 8787
USER tidemargin
VOLUME ["/data"]
ENTRYPOINT ["/usr/local/bin/tidemargin"]
