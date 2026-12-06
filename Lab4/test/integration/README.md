# 集成测试记录

## 测试对象与方法

- 测试文件：`server/lab4_integration_test.go`（副本：`../scripts/lab4_integration_test.go`）
- 测试函数：`TestLab4IntegrationBottomUpNineModules`
- 方法：**自底向上（Bottom-up）**。从数据访问层开始，每个阶段在上一阶段已验证的模块之上加入新模块；阶段 1～5 由测试代码直接调用 `service` 方法充当驱动模块（driver），阶段 6 用真实 HTTP 路由层替换驱动。
- 环境：PostgreSQL 17（`postgres:17-alpine`，每次测试在独立 schema 中迁移与注入示例数据），Go 1.26，`go test -race`；业务时钟由测试注入，起点 2027-03-01 12:00（北京时间）。

## 一组集成测试涉及的模块（9 个，满足“至少 5 个模块”）

| 阶段 | 新加入模块 | 职责 | 本阶段关键断言 |
|---|---|---|---|
| 1 | `store.go` | 迁移、示例数据、加锁、完整性校验 | `verifyStore` 通过 |
| 1 | `auth.go` | 注册、登录、会话解析 | 错误口令 401；令牌解析为 customer |
| 2 | `commands.go` | 命令鉴权、酒店范围、分派、幂等 | 顾客 / 他店工作人员 403 |
| 2 | `catalog.go` | 房量价格日历 | 本店工作人员改价成功；旧版本重复提交 409 `calendar_conflict` |
| 3 | `queries.go` | 搜索、逐晚报价、订单详情 | 搜索与报价反映新价格 666.00 元、可订 2 间 |
| 4 | `orders.go` | 整段预订、状态机 | 待确认/预占 → 已确认/承诺 → 已入住/在住占用 → 已退房/已消费；同键重放返回同一订单；可订间数 2→1；他店 404 |
| 5 | `stats.go` | 间夜与金额统计 | 已消费 2 间夜、金额 1332.00 元；顾客 403 |
| 5 | `incidents.go` | 异常预览、登记停售 | 影响订单数 1；他店 403；停售后报价 409 `unavailable`；订单关联异常 |
| 6 | `http.go` | 路由、令牌提取、JSON 解码、错误映射 | 无令牌 401；HTTP 结果与 service 层一致；快照不泄露手机号；非法 JSON 400；全流程后 `verifyStore` 仍通过 |

## 执行命令

```sh
cd server
export HOTEL_TEST_DATABASE_URL="postgres://postgres:lab4@127.0.0.1:55432/postgres?sslmode=disable"
go test -v -race -run TestLab4IntegrationBottomUpNineModules -coverprofile=../Lab4/test/integration/integration-coverage.out .
go test -v -race ./...
```

## 结果

- `integration-test.log`：本组集成测试 6 个阶段全部 PASS（7.38s），单独运行即覆盖服务端 45.0% 语句。
- `integration-module-coverage.txt` / `integration-coverage.html`：按模块统计的覆盖率，证明 9 个模块均被实际执行：

| 模块 | 覆盖语句 | 覆盖率 |
|---|---|---|
| store.go | 26/41 | 63.4% |
| auth.go | 59/88 | 67.0% |
| commands.go | 81/159 | 50.9% |
| catalog.go | 59/136 | 43.4% |
| queries.go | 196/303 | 64.7% |
| orders.go | 77/173 | 44.5% |
| stats.go | 44/57 | 77.2% |
| incidents.go | 34/131 | 26.0% |
| http.go | 52/135 | 38.5% |

- `integration-test-after-fix.log`：缺陷修复后全量回归（含既有两组 PostgreSQL 集成测试、单元测试、回归测试与模糊测试语料回放）全部 PASS（22.610s），竞态检测无告警。
