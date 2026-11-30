# 贡献指南

## 开发流程

1. Fork 仓库并创建分支（如 `feat/xxx`、`fix/xxx`）。
2. 修改前先确认可构建：`go build ./...`。
3. **先写测试，再改实现**（TDD）。Go 侧测试与被测文件同包同目录，命名为 `*_test.go`。
4. 提交前本地跑通：
   ```bash
   go vet ./...
   go build ./...
   go test ./... -count=1
   ```
5. 前端改动若涉及 `static/js/` 或 `static/index.html`，需同步跑源码直抽测试：
   ```bash
   for f in tools/static_tests/*.js; do node "$f"; done
   ```

## 提交信息

使用中文、约定式前缀，参考现有历史：

```
feat(scope): 新增能力
fix(scope): 修复问题
docs(scope): 文档
perf(scope): 性能
test(scope): 测试
chore: 杂务
```

## 不要提交

- 任何私钥、助记词、证书私钥文件（`*.hex`、`*_priv*.json`、`*.pem`）
- 本地测试数据与运行报告（`*_report.json`、`*_testdata.json`、`vc_*.json`）
- 编译产物与备份（`*.exe`、`*.bak-*`）

`.gitignore` 已覆盖上述模式；若发现遗漏请一并补上。

## 安全

发现安全问题请勿公开提 Issue，请通过仓库主页的联系方式私下告知。
