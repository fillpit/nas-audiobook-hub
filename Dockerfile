# Stage 1: Build React frontend on native build platform
FROM --platform=$BUILDPLATFORM node:22-alpine AS web-builder
WORKDIR /app/web
COPY web/package*.json ./
RUN if [ -f package-lock.json ]; then npm ci --no-audit --no-fund; else npm install --no-audit --no-fund; fi
COPY web/ ./
RUN npm run build

# Stage 2: Cross-compile pure-Go static binary (CGO_ENABLED=0) with embedded Web UI
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS go-builder
ARG TARGETOS
ARG TARGETARCH
ARG GOPROXY=https://goproxy.cn,https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /app
COPY go.mod go.sum ./
RUN go mod download
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY --from=web-builder /app/internal/webui/dist ./internal/webui/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-amd64} \
    go build -trimpath -ldflags="-s -w" -o /storyhub ./cmd/storyhub

# Stage 3: Minimal NAS runtime image
FROM alpine:3.21
RUN apk add --no-cache ffmpeg tzdata ca-certificates su-exec \
    && mkdir -p /downloads /audiobooks /audiobooks/.trash /podcasts /data/covers \
    && chown -R 99:100 /downloads /audiobooks /podcasts /data
ENV TZ=Asia/Shanghai \
    PUID=99 \
    PGID=100 \
    UMASK=022 \
    PORT=4534 \
    DOWNLOAD_DIR=/downloads \
    BOOK_DIR=/audiobooks \
    PODCAST_DIR=/podcasts \
    DATA_DIR=/data
EXPOSE 4534
VOLUME ["/downloads", "/audiobooks", "/podcasts", "/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget -qO- http://127.0.0.1:${PORT}/healthz >/dev/null 2>&1 || exit 1
COPY --from=go-builder /storyhub /usr/local/bin/storyhub
COPY --chmod=755 docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
CMD ["/usr/local/bin/storyhub"]
