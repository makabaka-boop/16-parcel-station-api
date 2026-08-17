# BENZHI_README — 评测构建说明

本文件说明如何使用 `benzhi.Dockerfile` 与 `build_benzhi_docker.sh` 在标准官方 Go 镜像中构建并运行本服务。

## 一、benzhi.Dockerfile 设计

- **基础镜像**：官方 `golang:1.23`（`FROM --platform=$BUILDPLATFORM golang:1.23`）。
- **保留完整 Go 工具链**：最终运行阶段仍基于 `golang:1.23`，进入容器即可执行 `go build ./...`、`go test ./...` 等命令。
- **构建时执行**：
  - `go mod download`（依赖优先拷贝 `go.mod`/`go.sum`，利用层缓存）
  - `go build ./...`（校验全部包可编译）
  - `go build -o /out/parcelstation .`（产出可运行二进制）
- **跨架构**：通过 `TARGETOS`/`TARGETARCH` 构建参数支持 `linux/amd64` 与 `linux/arm64`，`CGO_ENABLED=0` 静态编译。
- **数据持久化**：`VOLUME ["/data"]`，SQLite 文件写入 `/data/parcelstation.db`。
- **端口**：`EXPOSE 8121`。

## 二、构建脚本

`build_benzhi_docker.sh` 用法：

```bash
./build_benzhi_docker.sh              # 构建 linux/amd64 镜像（默认）
./build_benzhi_docker.sh arm64        # 构建 linux/arm64 镜像
./build_benzhi_docker.sh amd64 run    # 构建后运行（挂载 ./data -> /data，端口 8121）
```

脚本优先使用 `docker buildx`（支持多平台 `--platform linux/<arch>`），不可用时回退到普通 `docker build`。

## 三、手动构建示例

```bash
# linux/amd64
docker buildx build --platform linux/amd64 -f benzhi.Dockerfile -t parcelstation-benzhi:amd64 --load .

# linux/arm64
docker buildx build --platform linux/arm64 -f benzhi.Dockerfile -t parcelstation-benzhi:arm64 --load .

# 运行
docker run -d --name ps-benzhi -p 8121:8121 -v "$PWD/data:/data" parcelstation-benzhi:amd64
curl -s localhost:8121/health
```

## 四、在容器内校验可编译性

```bash
docker run --rm -it --entrypoint /bin/bash parcelstation-benzhi:amd64
# 容器内：
cd /app
go build ./...
go test ./...
go vet ./...
```

## 五、接口调用示例

```bash
# 健康检查
curl -s localhost:8121/health

# 入库
curl -s -X POST localhost:8121/api/v1/parcels \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"waybill_no":"SF1234567890","shelf_id":1,"recipient_name":"张三","recipient_phone":"13800138000"}'

# 取件核销（pickup_code 取入库返回值）
curl -s -X POST localhost:8121/api/v1/pickup \
  -H 'Content-Type: application/json' -H 'X-Operator: clerk' \
  -d '{"pickup_code":"193891","terminal":"T-001"}'

# 统计
curl -s localhost:8121/api/v1/stats/overview
```

更多接口与字段说明见 `README.md`。
