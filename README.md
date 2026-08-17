# 社区快递代收流转服务（纯后端 API）

16｜【纯后端API】社区快递代收流转服务
搭建一套面向小型社区驿站的纯后端接口系统，统一处理包裹入库、货架存放、通知和取件核销，供驿站人员、自助取件柜及物业内部程序调用。服务采用 Go 编写，SQLite 负责持久化，固定监听 8121 端口。围绕住户、快递公司、货架、包裹、取件记录、操作日志和通知管理设计资源，提供新增、详情、修改、软归档与分页查询接口；包裹列表支持按运单号、手机号后四位、快递公司、货架、入库日期和状态筛选。入库时校验运单号唯一、收件人和手机号格式有效、货架处于启用状态，并生成六位取件码；同一运单不得重复入库。取件时校验取件码和包裹状态，记录实际取件时间、核销终端与操作人，核销成功后释放货架占用，已取件包裹不得再次核销。支持包裹移架、退回快递公司和标记滞留，移架前确认目标货架容量充足，退回必须填写原因。入库、移架、取件和货架容量变化在事务内完成。提供今日入库、待取件、超过三日未取和各快递公司包裹数量统计。普通资源采用软删除，取件和状态历史长期保留，关键操作写入审计日志。通知管理模块建立通知模板、通知任务和发送记录模型：包裹入库后自动生成首次通知任务，超过指定时间未取可再次提醒，同一包裹同一通知类型一天只能生成一次任务（由数据库唯一约束保障，防并发重复）；发送结果分为待发送、成功和失败，失败记录原因与重试次数；普通查询脱敏手机号，补发前校验包裹仍处于待取或滞留状态；新增今日发送量、失败量和通知后取件率统计，通知创建、补发及状态变化写入审计日志。统一 JSON 返回、错误码与字段校验信息，包含自动建表、示例快递公司、健康检查、结构化日志及核心测试。交付独立多阶段 Dockerfile，使用官方跨平台镜像按目标架构编译，支持 linux/arm64 与 linux/amd64；通过 EXPOSE 暴露 8121，SQLite 文件写入可挂载的 /data 目录，并提供 benzhi.Dockerfile、构建脚本及 README 调用示例。

---

## 一、技术栈与特性

- **语言**：Go（标准库 `net/http`，Go 1.22+ 路由语法）
- **存储**：SQLite，驱动 `modernc.org/sqlite`（纯 Go，**无 CGO 依赖**，天然支持跨平台/跨架构静态编译）
- **端口**：固定监听 `8121`
- **数据目录**：SQLite 文件写入 `/data/parcelstation.db`（容器内可挂载卷）
- **日志**：结构化日志（`log/slog`，JSON 输出到 stdout）
- **事务**：入库、移架、取件、退回、滞留与货架容量变化均在单事务内完成
- **软删除**：普通资源（住户/快递公司/货架/包裹/通知模板）软归档；取件记录、状态历史与发送记录长期保留
- **审计**：关键操作写入 `operation_logs`
- **自动建表 + 示例数据**：启动时自动建表并写入 8 家示例快递公司与默认通知模板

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
# 通知统计：今日发送量 / 今日失败量 / 通知后取件率（及累计通知包裹数、其中已取件数）
curl -s localhost:8121/api/v1/stats/notify
```

### 5.7 操作日志 logs（审计）

```bash
curl -s 'localhost:8121/api/v1/logs?target_type=parcel&target_id=1&page=1&page_size=50'
# 也可查询通知任务审计：target_type=notify_task
curl -s 'localhost:8121/api/v1/logs?target_type=notify_task&target_id=1&page=1&page_size=50'
```

### 5.8 通知管理 notify

包裹入库后自动生成首次通知任务；超过指定时间未取可再次提醒。**同一包裹同一通知类型一天只能生成一次任务**（由数据库 `UNIQUE(parcel_id, type, notify_date)` 约束保障，防并发重复）。通知发送结果分为 `pending`(待发送) / `success`(成功) / `failed`(失败)，失败时记录原因与重试次数。普通查询（任务列表、发送记录）对手机号脱敏。手动补发前校验包裹仍处于待取(`stored`)或滞留(`stranded`)状态，已取件(`picked`)和已退回(`returned`)包裹不得继续通知。通知创建、补发及发送结果变化均写入审计日志。

- **通知类型**：`first`(入库首次通知) / `reminder`(超时未取提醒)
- **发送渠道**：`sms`（短信）
- **模板占位符**：`{{waybill_no}}` `{{recipient_name}}` `{{pickup_code}}` `{{shelf_code}}`

#### 5.8.1 通知模板 templates

```bash
# 新增（enabled 可选，默认 true）
curl -s -X POST localhost:8121/api/v1/notify/templates \
  -H 'Content-Type: application/json' -H 'X-Operator: alice' \
  -d '{"code":"SMS_FIRST","name":"入库取件通知","type":"first","channel":"sms","title":"您的包裹已到站","content":"【社区驿站】{{recipient_name}}您好，运单号 {{waybill_no}}，取件码 {{pickup_code}}","enabled":true}'
# 列表（可按 type 筛选:?type=first|reminder）
curl -s 'localhost:8121/api/v1/notify/templates?page=1&page_size=20&type=first'
# 详情 / 修改 / 软归档
curl -s localhost:8121/api/v1/notify/templates/1
curl -s -X PUT localhost:8121/api/v1/notify/templates/1 -H 'Content-Type: application/json' -d '{"code":"SMS_FIRST","name":"入库通知","type":"first","content":"...","enabled":true}'
curl -s -X DELETE localhost:8121/api/v1/notify/templates/1 -H 'X-Operator: alice'
```

#### 5.8.2 通知任务 tasks（分页查询、手动补发、发送结果登记）

```bash
# 分页查询（手机号脱敏；支持 parcel_id/type/status/notify_date 筛选）
curl -s 'localhost:8121/api/v1/notify/tasks?page=1&page_size=20&status=pending'
curl -s 'localhost:8121/api/v1/notify/tasks?parcel_id=1&type=first'

# 手动补发：将任务重置为待发送（先校验包裹仍处于 stored/stranded，picked/returned 不可补发）
curl -s -X POST localhost:8121/api/v1/notify/tasks/1/resend -H 'X-Operator: alice'

# 发送结果登记：status=success|failed（failed 必填 reason，失败时 retry_count+1，并写入发送记录）
curl -s -X POST localhost:8121/api/v1/notify/tasks/1/result \
  -H 'Content-Type: application/json' -H 'X-Operator: sender' \
  -d '{"status":"success"}'
curl -s -X POST localhost:8121/api/v1/notify/tasks/1/result \
  -H 'Content-Type: application/json' -H 'X-Operator: sender' \
  -d '{"status":"failed","reason":"运营商限流"}'

# 发送记录（手机号脱敏；可按 task_id / parcel_id 筛选）
curl -s 'localhost:8121/api/v1/notify/send-records?task_id=1&page=1&page_size=20'

# 手动触发超时提醒生成（overdue_hours 可选，默认 72）
curl -s -X POST localhost:8121/api/v1/notify/reminders/generate \
  -H 'Content-Type: application/json' -d '{"overdue_hours":72}'
```

> 后台定时任务：服务启动后周期执行超时提醒生成（默认每 60 分钟一次、超过 72 小时未取则提醒），可通过环境变量 `REMIND_INTERVAL`（如 `30m`）与 `REMIND_OVERDUE_HOURS` 调整。

### 5.9 健康检查

```bash
curl -s localhost:8121/health
```

## 六、校验规则小结

- **手机号**：`^1[3-9]\d{9}$`（11 位）
- **运单号**：6-40 位字母数字与连字符；**唯一**，同一运单不得重复入库
- **入库**：货架必须 `enabled && !archived && used<capacity`
- **取件码**：6 位数字，入库时生成，取件时校验
- **移架**：目标货架启用且容量充足；已取件/已退回不可移架
- **退回**：必须填写 `reason`
- **滞留**：仅 `stored` 状态可标记
- **归档货架**：`used=0` 方可软归档
- **通知任务每日唯一**：同一包裹同一通知类型一天仅生成一条任务（DB `UNIQUE(parcel_id,type,notify_date)`）
- **通知补发**：仅 `stored`/`stranded` 包裹可补发；`picked`/`returned` 不可继续通知
- **发送结果登记**：`failed` 必填 `reason`，失败时 `retry_count+1`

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
│   ├── repo_notify.go            # 通知模板/任务/发送记录仓储
│   ├── service.go                # 业务逻辑（校验、事务编排、通知生成）
│   ├── handler.go                # HTTP 处理器
│   ├── stats.go                  # 统计概览
│   ├── health.go                 # 健康检查
│   ├── router.go                 # 路由与日志中间件
│   └── app_test.go               # 核心测试
├── Dockerfile                    # 生产多阶段镜像
├── benzhi.Dockerfile            # 评测镜像（保留 Go 工具链）
├── build_benzhi_docker.sh       # 评测构建脚本
├── BENZHI_README.md
├── .gitignore / .dockerignore
└── README.md
```
