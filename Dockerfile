# 生产 Dockerfile —— 多阶段构建，按 TARGETOS/TARGETARCH 在容器内编译，兼容 linux/arm64 与 linux/amd64。
# 使用官方 golang 跨平台镜像；最终镜像基于 scratch。
# syntax=docker/dockerfile:1.7

FROM --platform=$BUILDPLATFORM golang:1.23-alpine AS builder

ARG TARGETOS
ARG TARGETARCH
ENV CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH}

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN go build -trimpath -ldflags="-s -w" -o /out/parcelstation .

FROM scratch
# CA 证书（modernc.org/sqlite 为纯 Go，无 libc 依赖）
COPY --from=builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=builder /out/parcelstation /parcelstation
VOLUME ["/data"]
ENV DATA_DIR=/data PORT=8121
EXPOSE 8121
ENTRYPOINT ["/parcelstation"]
