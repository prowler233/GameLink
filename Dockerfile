ARG GO_IMAGE=golang:1.25-alpine
ARG NODE_IMAGE=node:24-alpine
ARG MYSQL_IMAGE=mysql:8.4
ARG REDIS_IMAGE=redis:7.4-alpine

FROM ${NODE_IMAGE} AS frontend
WORKDIR /web
COPY web/package*.json ./
RUN npm ci --registry=https://registry.npmmirror.com
COPY web/ ./
RUN npm run build

FROM ${GO_IMAGE} AS base
RUN apk add --no-cache build-base
WORKDIR /app
ENV GOPROXY=https://goproxy.cn,https://proxy.golang.org,direct
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY migrations ./migrations
COPY tests ./tests

FROM base AS test
CMD ["go", "test", "-race", "-count=1", "-v", "./..."]

FROM base AS build
RUN --mount=type=cache,target=/root/.cache/go-build CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /gamelink ./cmd/server

FROM ${REDIS_IMAGE} AS redis-runtime
RUN mkdir /redis-bundle && cp /usr/local/bin/redis-server /redis-bundle/ && cp /lib/ld-musl-*.so.1 /redis-bundle/ && cp /usr/lib/libssl.so.3 /usr/lib/libcrypto.so.3 /redis-bundle/ && ln -s "$(basename /lib/ld-musl-*.so.1)" "/redis-bundle/libc.musl-$(uname -m).so.1"

FROM ${MYSQL_IMAGE} AS runtime
WORKDIR /app
COPY --from=build /gamelink /app/gamelink
COPY --from=frontend /web/dist /app/web
COPY --from=redis-runtime /redis-bundle /opt/redis
COPY licenses /app/licenses
COPY LICENSE THIRD_PARTY_NOTICES.md /app/
COPY deploy/entrypoint.sh /app/entrypoint.sh
RUN chmod 755 /app/entrypoint.sh
ENV WEB_DIR=/app/web HTTP_ADDR=:8080 REDIS_ADDR=127.0.0.1:6379
EXPOSE 8080
HEALTHCHECK --interval=5s --timeout=3s --start-period=120s --retries=12 CMD curl -fsS --max-time 2 http://127.0.0.1:8080/health/ready || exit 1
ENTRYPOINT ["/app/entrypoint.sh"]
