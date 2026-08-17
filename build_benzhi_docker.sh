#!/usr/bin/env bash
# build_benzhi_docker.sh —— 构建并可选运行 benzhi.Dockerfile 镜像
# 用法:
#   ./build_benzhi_docker.sh              # 构建 linux/amd64 镜像
#   ./build_benzhi_docker.sh arm64         # 构建 linux/arm64 镜像
#   ./build_benzhi_docker.sh amd64 run     # 构建后运行（挂载 ./data 到 /data）
set -euo pipefail

ARCH="${1:-amd64}"
ACTION="${2:-build}"
IMAGE_NAME="parcelstation-benzhi"
TAG="${IMAGE_NAME}:${ARCH}"

cd "$(dirname "$0")"

# 优先使用 buildx（支持多平台）；不可用时回退到普通 build
if docker buildx version >/dev/null 2>&1; then
    echo ">> buildx 构建 ${TAG} (linux/${ARCH})"
    docker buildx build \
        --platform "linux/${ARCH}" \
        -f benzhi.Dockerfile \
        -t "${TAG}" \
        --load \
        .
else
    echo ">> 普通 docker 构建 ${TAG} (linux/${ARCH})"
    docker build \
        -f benzhi.Dockerfile \
        -t "${TAG}" \
        .
fi

echo ">> 构建完成: ${TAG}"

if [[ "${ACTION}" == "run" ]]; then
    mkdir -p ./data
    echo ">> 运行容器，端口 8121，数据目录挂载 $(pwd)/data:/data"
    docker run --rm -it \
        -p 8121:8121 \
        -v "$(pwd)/data:/data" \
        "${TAG}"
fi
