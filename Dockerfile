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
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o /waterline ./cmd/waterline

# ---- runtime ----
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /waterline /waterline
EXPOSE 8787
USER nonroot:nonroot
ENTRYPOINT ["/waterline"]
