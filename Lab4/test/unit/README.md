# 单元测试与覆盖率记录

- 测试文件：`server/lab4_unit_test.go`
- 被测子功能：住宿日期与可售边界校验（`parseDate`、`stayDates`、`validateStay`、`validateSale`）
- 执行命令：
  ```sh
  cd server
  go test -v -run TestLab4Unit -coverprofile=../Lab4/test/unit/coverage.out ./...
  go tool cover -func=../Lab4/test/unit/coverage.out
  go tool cover -html=../Lab4/test/unit/coverage.out -o ../Lab4/test/unit/coverage.html
  ```
- 测试规模：3 个测试函数共 32 个表驱动子用例（`TestLab4UnitParseDate` 11 条、`TestLab4UnitStayDates` 9 条、`TestLab4UnitValidateStayAndSale` 12 条），全部通过。
- 覆盖率结果：`parseDate` 100.0%、`stayDates` 100.0%、`validateStay` 100.0%、`validateSale` 100.0%（详见 `coverage.txt` 与 `coverage.html`）。
