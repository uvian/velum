# syntax=docker/dockerfile:1

# 1) 源码多阶段构建（适合本地 docker compose up -d --build）
FROM golang:1.27-alpine AS builder
WORKDIR /src
RUN apk add --no-cache git patch make bash ca-certificates
COPY . .
RUN make vendor && make patches && \
    CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" \
      -o /out/xboard-core ./cmd/xboard-core

# 2) 运行时基础镜像
FROM alpine:3.21 AS runtime-base
RUN apk add --no-cache ca-certificates tzdata wget
ENV GODEBUG=multipathtcp=0 \
    TZ=Asia/Shanghai
WORKDIR /etc/xboard-core
ENTRYPOINT ["/usr/local/bin/xboard-core", "-c", "/etc/xboard-core/config.yaml"]

# 3) CI Release 预编译产物打包目标（--target prebuilt）
FROM runtime-base AS prebuilt
ARG TARGETARCH
COPY dist/xboard-core-linux-${TARGETARCH} /usr/local/bin/xboard-core
RUN chmod 0755 /usr/local/bin/xboard-core

# 4) 默认目标（本地 docker build 直接可用）
FROM runtime-base AS final
COPY --from=builder /out/xboard-core /usr/local/bin/xboard-core
