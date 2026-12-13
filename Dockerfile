# syntax=docker/dockerfile:1

# 1) 源码多阶段构建（适合本地 docker compose up -d --build）
FROM golang:1.27-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git patch make bash ca-certificates

# 分层缓存：先只拷贝补丁与构建脚本，修改业务 Go 代码不会触发重新 clone Xray/REALITY
COPY Makefile ./
COPY scripts/apply-patches.sh scripts/apply-patches.sh
COPY third_party/xray/patches third_party/xray/patches
COPY third_party/reality/patches third_party/reality/patches
RUN make vendor && make patches

# 依赖层：仅 go.mod / go.sum 变化时重新下载模块
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

# 编译层：复用 BuildKit Go 编译缓存
COPY cmd cmd
COPY internal internal
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" \
      -o /out/velum ./cmd/velum

# 2) 运行时基础镜像（最小权限：固定 UID/GID 10001 非特权用户，对齐 deploy/velum.service）
FROM alpine:3.21 AS runtime-base
RUN apk add --no-cache ca-certificates tzdata wget && \
    addgroup -g 10001 -S velum && \
    adduser -u 10001 -S -G velum -h /var/lib/velum -s /sbin/nologin velum && \
    mkdir -p /etc/velum /var/log/velum /var/lib/velum && \
    chown -R 10001:10001 /etc/velum /var/log/velum /var/lib/velum
ENV GODEBUG=multipathtcp=0 \
    TZ=Asia/Shanghai \
    VELUM_CERT_DIR=/var/lib/velum/certs
WORKDIR /etc/velum
ENTRYPOINT ["/usr/local/bin/velum", "-c", "/etc/velum/config.yaml"]

# 3) CI Release 预编译产物打包目标（--target prebuilt）
FROM runtime-base AS prebuilt
ARG TARGETARCH
COPY --chown=0:0 dist/velum-linux-${TARGETARCH} /usr/local/bin/velum
RUN chmod 0755 /usr/local/bin/velum && \
    apk add --no-cache libcap-setcap && \
    setcap cap_net_bind_service=+ep /usr/local/bin/velum && \
    apk del libcap-setcap
USER 10001:10001

# 4) 默认目标（本地 docker build 直接可用）
FROM runtime-base AS final
COPY --from=builder --chown=0:0 /out/velum /usr/local/bin/velum
RUN chmod 0755 /usr/local/bin/velum && \
    apk add --no-cache libcap-setcap && \
    setcap cap_net_bind_service=+ep /usr/local/bin/velum && \
    apk del libcap-setcap
USER 10001:10001
