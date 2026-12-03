# 集成测试记录

- 测试文件：`server/lab4_integration_test.go`
- 测试方法：自底向上集成测试，组装真实 PostgreSQL 17 数据库（独立 schema 隔离）、`service` 事务逻辑与 `s.routes(...)` HTTP 处理器。
- 完整业务链路：`TestLab4IntegrationEndToEndBookingFulfillment` 验证“注册顾客 -> 搜索可用房型与逐晚报价 -> 提交预订并校验库存预占扣减 -> 管理员创建本店与他店工作人员 -> 验证顾客与跨店越权被拒（403/404）-> 本店工作人员确认接单、办理入住、办理退房并验证逐晚消费与释放”。
- 执行命令：
  ```sh
  cd server
  HOTEL_TEST_DATABASE_URL="postgres://postgres:lab4@127.0.0.1:55432/postgres?sslmode=disable" go test -v -race ./...
  ```
- 产出日志：
  - `integration-test.log`：植入缺陷期全量测试运行记录（全部通过，耗时 21.642s，并发竞态检测无告警）。
  - `integration-test-after-fix.log`：缺陷修复后全量回归与集成测试最终记录。
