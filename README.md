# 社区快递代收流转服务（纯后端 API）

16｜【纯后端API】社区快递代收流转服务
搭建一套面向小型社区驿站的纯后端接口系统，统一处理包裹入库、货架存放、通知和取件核销，供驿站人员、自助取件柜及物业内部程序调用。服务采用 Go 编写，SQLite 负责持久化，固定监听 8121 端口。围绕住户、快递公司、货架、包裹、取件记录和操作日志设计资源，提供新增、详情、修改、软归档与分页查询接口；包裹列表支持按运单号、手机号后四位、快递公司、货架、入库日期和状态筛选。入库时校验运单号唯一、收件人和手机号格式有效、货架处于启用状态，并生成六位取件码；同一运单不得重复入库。取件时校验取件码和包裹状态，记录实际取件时间、核销终端与操作人，核销成功后释放货架占用，已取件包裹不得再次核销。支持包裹移架、退回快递公司和标记滞留，移架前确认目标货架容量充足，退回必须填写原因。入库、移架、取件和货架容量变化在事务内完成。提供今日入库、待取件、超过三日未取和各快递公司包裹数量统计。普通资源采用软删除，取件和状态历史长期保留，关键操作写入审计日志。统一 JSON 返回、错误码与字段校验信息，包含自动建表、示例快递公司、健康检查、结构化日志及核心测试。代码总量不超过 3000 行。交付独立多阶段 Dockerfile，使用官方跨平台镜像按目标架构编译，支持 linux/arm64 与 linux/amd64；通过 EXPOSE 暴露 8121，SQLite 文件写入可挂载的 /data 目录，并提供 benzhi.Dockerfile、构建脚本及 README 调用示例。

---

## 一、技术栈与特性

- **语言**：Go（标准库 `net/http`，Go 1.22+ 路由语法）
- **存储**：SQLite，驱动 `modernc.org/sqlite`（纯 Go，**无 CGO 依赖**，天然支持跨平台/跨架构静态编译）
- **端口**：固定监听 `8121`
- **数据目录**：SQLite 文件写入 `/data/parcelstation.db`（容器内可挂载卷）
- **日志**：结构化日志（`log/slog`，JSON 输出到 stdout）
- **事务**：入库、移架、取件、退回、滞留与货架容量变化均在单事务内完成
- **软删除**：普通资源（住户/快递公司/货架/包裹）软归档；取件记录与状态历史长期保留
- **审计**：关键操作写入 `operation_logs`
- **自动建表 + 示例快递公司**：启动时自动建表并写入 8 家示例快递公司

## 二、快速开始（本地）

```bash
# 运行（默认监听 :8121，数据写入 ./data 或容器 /data）
go run .                # DATA_DIR 默认 /data，本地可: DATA_DIR=./data go run .
# 或编译运行
go build -o parcelstation . && DATA_DIR=./data ./parcelstation

# 健康检查
curl -s localhost:8121/health
```

## 三、Docker 部署

### 生产镜像（多阶段、按目标架构在容器内编译）

```bash
# linux/amd64
docker buildx build --platform linux/amd64 -t parcelstation:amd64 --load -f Dockerfile .
# linux/arm64
docker buildx build --platform linux/arm64 -t parcelstation:arm64 --load -f Dockerfile .

# 运行（挂载 /data 持久化 SQLite）
docker run -d --name parcelstation -p 8121:8121 -v "$PWD/data:/data" parcelstation:amd64
```

### 评测镜像（benzhi.Dockerfile，保留完整 Go 工具链）

```bash
# 使用构建脚本（见 build_benzhi_docker.sh）
./build_benzhi_docker.sh amd64        # 构建并打 tag
./build_benzhi_docker.sh arm64       # 构建 arm64
./build_benzhi_docker.sh amd64 run    # 构建后直接运行
```

> `benzhi.Dockerfile` 基于官方 `golang` 镜像，构建时执行 `go mod download` 与 `go build ./...`，运行阶段保留 Go 工具链，便于在容器内重新编译校验。

## 四、统一返回与错误码

所有接口统一返回 JSON：

```json
{ "code": 0, "message": "ok", "data": { ... } }
```

分页接口 `data` 结构：

```json
{ "code": 0, "message": "ok",
  "data": { "list": [ ... ], "total": 100, "page": 1, "page_size": 20 } }
```

| code  | 含义               | HTTP |
|-------|--------------------|------|
| 0     | 成功               | 200  |
| 1001  | 参数校验失败       | 400  |
| 1002  | 资源不存在         | 404  |
| 1003  | 冲突（运单号重复等）| 409  |
| 1004  | 货架未启用         | 400  |
| 1005  | 货架容量不足       | 409  |
| 1006  | 取件码无效         | 400  |
| 1007  | 包裹已取件         | 409  |
| 1008  | 状态流转非法       | 409  |
| 2001  | 内部错误           | 500  |

操作人通过请求头 `X-Operator` 传递（缺省 `system`）；取件核销终端通过请求体 `terminal` 传递。

## 五、资源与接口

### 5.1 住户 residents

```bash
# 新增
curl -s -X POST localhost:8121/api/v1/residents \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"name":"张三","phone":"13800138000","room":"1-101"}'

# 详情
curl -s localhost:8121/api/v1/residents/1
# 修改
curl -s -X PUT localhost:8121/api/v1/residents/1 \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"name":"张三","phone":"13800138000","room":"1-102"}'
# 软归档
curl -s -X DELETE localhost:8121/api/v1/residents/1 -H 'X-Operator: alice'
# 分页查询
curl -s 'localhost:8121/api/v1/residents?page=1&page_size=20'
```

### 5.2 快递公司 couriers

```bash
# 新增
curl -s -X POST localhost:8121/api/v1/couriers \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"name":"顺丰速运","code":"SF","contact":"顺丰客服","phone":"95338"}'
# 列表（含归档:?archived=1）
curl -s 'localhost:8121/api/v1/couriers?page=1&page_size=20'
# 详情 / 修改 / 软归档
curl -s localhost:8121/api/v1/couriers/1
curl -s -X PUT localhost:8121/api/v1/couriers/1 -H 'Content-Type: application/json' -d '{"name":"顺丰速运","code":"SF","contact":"客服","phone":"95338"}'
curl -s -X DELETE localhost:8121/api/v1/couriers/1
```

### 5.3 货架 shelves

```bash
# 新增（enabled 可选，默认 true）
curl -s -X POST localhost:8121/api/v1/shelves \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"code":"A-01","name":"A区1号","capacity":20,"enabled":true}'
# 列表 / 详情 / 修改 / 软归档（归档要求 used=0）
curl -s 'localhost:8121/api/v1/shelves?page=1&page_size=20'
curl -s localhost:8121/api/v1/shelves/1
curl -s -X PUT localhost:8121/api/v1/shelves/1 -H 'Content-Type: application/json' -d '{"code":"A-01","name":"A区1号","capacity":30,"enabled":true}'
curl -s -X DELETE localhost:8121/api/v1/shelves/1
```

### 5.4 包裹 parcels

```bash
# 入库（校验运单号唯一、收件人/手机号格式、货架启用；生成六位取件码；占用货架容量）
curl -s -X POST localhost:8121/api/v1/parcels \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"waybill_no":"SF1234567890","shelf_id":1,"resident_id":1,"courier_id":1,"recipient_name":"张三","recipient_phone":"13800138000"}'
# 返回示例: {"code":0,"message":"stored","data":{...,"pickup_code":"193891","status":"stored",...}}

# 详情
curl -s localhost:8121/api/v1/parcels/1

# 修改收件人信息
curl -s -X PUT localhost:8121/api/v1/parcels/1 -H 'Content-Type: application/json' \
  -d '{"waybill_no":"SF1234567890","shelf_id":1,"recipient_name":"张三","recipient_phone":"13800138000"}'

# 分页查询（支持筛选）
curl -s 'localhost:8121/api/v1/parcels?page=1&page_size=20&status=stored'
curl -s 'localhost:8121/api/v1/parcels?waybill_no=SF1234'
curl -s 'localhost:8121/api/v1/parcels?phone_last4=8000'
curl -s 'localhost:8121/api/v1/parcels?courier_id=1'
curl -s 'localhost:8121/api/v1/parcels?shelf_id=1'
curl -s 'localhost:8121/api/v1/parcels?stored_date=2026-08-16'
curl -s 'localhost:8121/api/v1/parcels?status=stranded'

# 软归档
curl -s -X DELETE localhost:8121/api/v1/parcels/1

# 移架（校验目标货架启用且容量充足，事务内调整容量）
curl -s -X POST localhost:8121/api/v1/parcels/1/move \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"target_shelf_id":2}'

# 退回快递公司（必须填写 reason，释放货架容量）
curl -s -X POST localhost:8121/api/v1/parcels/1/return \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"reason":"收件人拒收"}'

# 标记滞留（body 可选，可带 reason；仅 stored 可标记）
curl -s -X POST localhost:8121/api/v1/parcels/1/stranded \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"reason":"超过三日未取"}'
```

### 5.5 取件核销 pickup

```bash
# 核销（校验取件码与包裹状态；记录取件时间/终端/操作人；释放货架容量；已取件不得再次核销）
curl -s -X POST localhost:8121/api/v1/pickup \
  -H 'Content-Type: application/json' -H 'X-Operator: clerk' \
  -d '{"pickup_code":"193891","terminal":"T-001"}'

# 取件记录（长期保留，可按 parcel_id 筛选）
curl -s 'localhost:8121/api/v1/pickup/records?parcel_id=1&page=1&page_size=20'
```

### 5.6 统计 stats

```bash
# 今日入库 / 待取件 / 超过三日未取 / 各快递公司包裹数量（及滞留、今日已取、累计退回）
curl -s localhost:8121/api/v1/stats/overview
```

### 5.7 操作日志 logs（审计）

```bash
curl -s 'localhost:8121/api/v1/logs?target_type=parcel&target_id=1&page=1&page_size=50'
```

### 5.8 健康检查

```bash
curl -s localhost:8121/health
```

### 5.9 库存盘点 inventory（盘点单 / 明细 / 差异 / 统计）

围绕货架包裹实物与系统台账的核对，提供盘点单创建、实物登记、提交识别差异、差异处理与统计共 **9 个接口**。

- **盘点范围 scope**：`single`（单货架，须传 `shelf_id`）/ `all`（创建时全部未归档货架的快照）
- **盘点单 status**：`draft`（进行中，可登记实物）→ `submitted`（已提交，差异待确认）→ `confirmed`（已确认，差异处理完毕，不得再修改）
- **三类差异**：`missing`（系统有实物无）/ `extra`（实物有系统无）/ `shelf_mismatch`（货架位置不一致）
- **差异 status**：`pending`（待处理）/ `resolved`（已处理）
- **三种确认 action**：`mark_exception`（标记关联包裹滞留）/ `move`（移至目标货架）/ `correct_capacity`（按实物盘点数更正货架 used）

| #  | 方法 | 路径 | 说明 |
|----|------|------|------|
| 1  | POST | /api/v1/audits | 创建盘点单（draft），保存货架 used 快照与在架包裹明细快照 |
| 2  | GET  | /api/v1/audits | 分页查询盘点单，支持 status/scope/shelf_id 筛选 |
| 3  | GET  | /api/v1/audits/{id} | 盘点单详情 |
| 4  | GET  | /api/v1/audits/{id}/items | 分页查询盘点明细（系统快照 + 实物登记） |
| 5  | POST | /api/v1/audits/{id}/actual | 登记盘点实际包裹（仅 draft） |
| 6  | POST | /api/v1/audits/{id}/submit | 提交盘点单，识别并持久化三类差异（仅 draft） |
| 7  | GET  | /api/v1/audits/{id}/discrepancies | 分页查询盘点差异，支持 status 筛选 |
| 8  | POST | /api/v1/audit-discrepancies/{id}/confirm | 确认（处理）盘点差异（仅 submitted 盘点的 pending 差异） |
| 9  | GET  | /api/v1/stats/audits | 盘点模块统计概览 |

```bash
# 1) 创建盘点单：single 须传 shelf_id；事务内保存货架 used 快照与在架包裹（stored/stranded）明细快照
#    同范围已有未结束（draft/submitted）盘点 → 冲突 1003
curl -s -X POST localhost:8121/api/v1/audits \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"scope":"single","shelf_id":1}'
curl -s -X POST localhost:8121/api/v1/audits \
  -H 'Content-Type: application/json' -d '{"scope":"all"}'
# 返回示例: {"code":0,"message":"created","data":{"id":1,"code":"AUD2026081700123","scope":"single","status":"draft","shelf_id":1,"parcel_count":3,...}}

# 2) 分页查询盘点单（支持 status/scope/shelf_id 筛选）
curl -s 'localhost:8121/api/v1/audits?page=1&page_size=20&status=submitted&scope=all'
# 3) 盘点单详情
curl -s localhost:8121/api/v1/audits/1
# 4) 分页查询盘点明细（系统快照 + 实物登记）
curl -s 'localhost:8121/api/v1/audits/1/items?page=1&page_size=20'

# 5) 登记盘点实际包裹（仅 draft 可登记；命中快照明细则更新实物信息，否则新建「实物有系统无」明细）
#    actual_shelf_id 必须存在且属于本次盘点范围；waybill_no 6-40 位字母数字与连字符
curl -s -X POST localhost:8121/api/v1/audits/1/actual \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"waybill_no":"SF1234567890","actual_shelf_id":1}'

# 6) 提交盘点单：仅 draft 可提交，事务内识别并持久化三类差异（pending），置为 submitted
curl -s -X POST localhost:8121/api/v1/audits/1/submit -H 'X-Operator: alice'
# 返回示例: {"code":0,"message":"ok","data":{"status":"submitted","matched_count":2,"missing_count":1,"extra_count":1,"mismatch_count":1,"pending_count":3,...}}

# 7) 分页查询盘点差异（支持 status=pending/resolved 筛选）
curl -s 'localhost:8121/api/v1/audits/1/discrepancies?page=1&page_size=20&status=pending'

# 8) 确认（处理）盘点差异：仅 submitted 盘点单上的 pending 差异可处理；pending 归零则盘点单置为 confirmed
#    move：包裹须 stored/stranded，移至 target_shelf_id（事务内更新包裹位置、源 used-1、目标 used+1）
curl -s -X POST localhost:8121/api/v1/audit-discrepancies/1/confirm \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"action":"move","target_shelf_id":2,"reason":"移至实物所在货架"}'
#    mark_exception：将关联包裹由 stored 标记为 stranded（已 stranded 保留，幂等）
curl -s -X POST localhost:8121/api/v1/audit-discrepancies/1/confirm \
  -H 'Content-Type: application/json' -d '{"action":"mark_exception","reason":"实物缺失登记异常"}'
#    correct_capacity：按该货架实物盘点数（去重）精确更正 shelves.used
curl -s -X POST localhost:8121/api/v1/audit-discrepancies/1/confirm \
  -H 'Content-Type: application/json' -d '{"action":"correct_capacity","target_shelf_id":1}'

# 9) 盘点模块统计概览
curl -s localhost:8121/api/v1/stats/audits
# 返回示例: {"code":0,"message":"ok","data":{"completed_orders":2,"total_items":20,"matched_items":16,"accuracy_rate":0.8,"pending_discrepancies":1}}
```

盘点模块涉及的错误码：`1001`（scope/缺参/waybill 格式等参数校验）、`1002`（盘点单/货架/包裹/差异/明细不存在）、`1003`（同范围已有未结束盘点、DB 唯一约束冲突）、`1004`（move 目标货架未启用）、`1005`（move 目标货架容量不足、correct_capacity 实物数超 capacity）、`1008`（非 draft 登记/提交、非 submitted 确认差异、已 resolved 差异、包裹状态不可 move/mark_exception 等状态流转非法）。盘点单编码格式为 `AUD<YYYYMMDD><5位随机>`。

## 六、校验规则小结

- **手机号**：`^1[3-9]\d{9}$`（11 位）
- **运单号**：6-40 位字母数字与连字符；**唯一**，同一运单不得重复入库
- **入库**：货架必须 `enabled && !archived && used<capacity`
- **取件码**：6 位数字，入库时生成，取件时校验
- **移架**：目标货架启用且容量充足；已取件/已退回不可移架
- **退回**：必须填写 `reason`
- **滞留**：仅 `stored` 状态可标记
- **归档货架**：`used=0` 方可软归档
- **盘点 scope**：`single` 须传 `shelf_id`，`all` 以创建时遍历到的未归档货架为固定快照
- **盘点并发**：同范围已有未结束（`draft`/`submitted`）盘点 → 冲突；DB 唯一索引兜底
- **盘点登记**：仅 `draft` 可登记实物；`actual_shelf_id` 须存在且属于盘点范围；`waybill_no` 6-40 位
- **盘点提交**：仅 `draft` 可提交；提交即识别 `missing`/`extra`/`shelf_mismatch` 并持久化（pending）
- **差异确认**：仅 `submitted` 盘点单的 `pending` 差异可处理；`pending` 归零则盘点单置 `confirmed`
- **差异 move**：包裹须 `stored`/`stranded`；目标货架须 `enabled && !archived && used<capacity` 且不能与源货架相同（事务内迁架并调整容量）
- **差异 mark_exception**：将关联包裹 `stored→stranded`（已 `stranded` 保留，幂等）
- **差异 correct_capacity**：按该货架去重实物盘点数精确更正 `shelves.used`，不得超 `capacity`

## 七、构建与测试

```bash
gofmt -w .
go mod tidy
go test ./...
go build ./...
```

## 八、目录结构

```
.
├── main.go                      # 入口：配置、优雅启停
├── go.mod / go.sum
├── internal/app/
│   ├── model.go                 # 资源模型与状态常量
│   ├── response.go               # 统一返回、错误码、appError
│   ├── store.go                  # DB 连接、自动建表、种子数据、事务辅助
│   ├── timeutil.go               # 时间戳格式化/解析
│   ├── repo.go                  # 住户/快递/货架/包裹/取件/日志仓储查询
│   ├── repo_parcel.go            # 包裹写入/状态流转仓储
│   ├── repo_inventory.go         # 盘点单/明细/差异仓储查询
│   ├── service.go                # 业务逻辑（校验、事务编排）
│   ├── service_inventory.go      # 盘点业务逻辑（快照、差异识别、差异处理、统计）
│   ├── handler.go                # HTTP 处理器
│   ├── handler_inventory.go      # 盘点 HTTP 处理器
│   ├── stats.go                  # 统计概览
│   ├── health.go                 # 健康检查
│   ├── router.go                 # 路由与日志中间件
│   ├── app_test.go               # 核心测试
│   └── inventory_api_test.go     # 盘点 HTTP 接口测试
├── Dockerfile                    # 生产多阶段镜像
├── benzhi.Dockerfile            # 评测镜像（保留 Go 工具链）
├── build_benzhi_docker.sh       # 评测构建脚本
├── BENZHI_README.md
├── .gitignore / .dockerignore
└── README.md
```
