# 贡献指南

TideMargin 是一个 Go + React 的单二进制容量评审系统。欢迎 issue、设计讨论和 PR，尤其是真实接入场景的反馈。

## 开发环境

- Go 1.22+
- Node 20+
- 可选：本地 Prometheus，用于验证连接器

```bash
make build      # 构建 web + Go，产物在 bin/tidemargin
make test       # go test ./...
make vet        # go vet ./...
cd web && npm run build
```

开发模式：

```bash
go run ./cmd/tidemargin -addr :8787 -web ./web/dist
cd web && npm run dev
```

## 提交前

1. `go test ./...` 通过。
2. `go vet ./...` 通过。
3. `cd web && npm run build` 通过。
4. 新增 API 或行为变更同步更新 `README.md` / `docs/`。
5. 不提交 `tidemargin.db`、`.env`、真实凭据、内部域名或客户数据。

## 代码约定

- 后端保持 `net/http` 标准库，不引入 Web 框架；store 之外不直接写 SQL。
- 新连接器实现 `internal/connector` 的 `Connector` / `MetricsConnector` / `InventoryConnector` 契约，并在 `registry.go` 注册 Descriptor。
- 连接器密钥只保存环境变量名，不保存明文。
- 前端沿用 `web/src/styles.css` 的 CSS 变量与组件类，不新增一套设计系统。
- 评审状态变更必须经过 `internal/api/reviews.go` 的状态机，不能直接改库。
- 权限检查放在服务端；前端隐藏按钮只是体验优化。

## PR

- 一个 PR 只做一件事，标题写清楚“为什么”而不是“改了什么”。
- 附上验证方式：命令、截图、curl 输出或测试名。
- 破坏性变更先开 issue 讨论，并在 `CHANGELOG.md` 记录。

## 行为准则

- 对事不对人；技术判断要有证据。
- 不接纳包含真实客户数据、内部凭据、未授权扫描结果的贡献。
- 维护者可以拒绝不符合项目边界（监控大盘、CMDB 主数据、FinOps 账单、自动扩缩容执行器）的功能。
