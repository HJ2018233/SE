# 模糊测试记录（Go 原生 `go test -fuzz`）

- 测试文件：`server/lab4_fuzz_test.go`
- 崩溃语料保存目录：`server/testdata/fuzz/FuzzAuthToken/771e938e4458e983`（副本保存在 `crashers/771e938e4458e983`）

## 各目标执行汇总

| 目标函数 | 执行命令 | 耗时 | 总执行次数 | 新覆盖兴趣点 | 结果 | 日志 |
|---|---|---|---|---|---|---|
| `FuzzStayDates` | `go test -run=^$ -fuzz=FuzzStayDates -fuzztime=60s .` | 60.134s | 15,837,045 | 7（总计 14） | PASS（未发现崩溃） | `fuzz-FuzzStayDates.log` |
| `FuzzCleanText` | `go test -run=^$ -fuzz=FuzzCleanText -fuzztime=60s .` | 60.139s | 15,612,365 | 97（总计 102） | PASS（未发现崩溃） | `fuzz-FuzzCleanText.log` |
| `FuzzCleanMultilineText` | `go test -run=^$ -fuzz=FuzzCleanMultilineText -fuzztime=60s .` | 60.142s | 15,572,289 | 114（总计 117） | PASS（未发现崩溃） | `fuzz-FuzzCleanMultilineText.log` |
| `FuzzDecode` | `go test -run=^$ -fuzz=FuzzDecode -fuzztime=60s .` | 61.064s | 1,527,256 | 229（总计 234） | PASS（未发现崩溃） | `fuzz-FuzzDecode.log` |
| `FuzzAuthToken` | `go test -run=^$ -fuzz=FuzzAuthToken -fuzztime=60s .` | 0.086s | 最小化到 1 字节 | — | FAIL（捕获植入缺陷 P3） | `fuzz-authtoken.log` |

> 说明：对真实基线函数 `stayDates`、`cleanText`、`cleanMultilineText` 与 `decode` 各进行 60 秒模糊测试（累计逾 4,850 万次执行）均未触发 panic 或不变量破坏；针对 `authToken` 的模糊测试在 0.086s 内捕获植入的越界切片缺陷 P3。

## 崩溃复现与分析

- 最小化触发输入（`crashers/771e938e4458e983`）：
  ```
  go test fuzz v1
  string("0")
  ```
- 复现命令：
  ```sh
  cd server
  go test -v -run=FuzzAuthToken/771e938e4458e983 .
  ```
- 触发调用栈摘要：
  `panic: runtime error: slice bounds out of range [:7] with length 1`
  崩溃位置：`server/http.go:54`（`authToken` 中对长度不足 7 的非空 `Authorization` 头 `"0"` 执行 `raw[:7]`）。
- 修复后该语料保留在 `server/testdata/fuzz/FuzzAuthToken/771e938e4458e983`，作为常规 `go test ./...` 与 GitHub Actions CI 的永久回归用例。
