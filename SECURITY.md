# 安全策略

## 支持范围

安全修复只保证落在最近一个 release 的 `main` 分支上。更早版本请先升级。

## 私下报告

请不要在公开 issue、讨论区或 PR 中披露安全问题。请通过 GitHub Security Advisories（仓库 Security → Report a vulnerability）私下联系维护者，并尽量包含：

- 受影响版本、部署方式（源码 / Docker）、是否启用 LDAP；
- 复现步骤或最小 PoC；
- 影响判断：未授权读、未授权写、会话劫持、权限提升、拒绝服务等；
- 你希望的处理方式与可公开时间。

维护者会尽快确认，并在修复发布后致谢（如果你愿意署名）。

## 部署基线

- 首次初始化（创建第一个管理员）请在受信网络或本机完成，完成后再暴露端口。
- 生产环境请放在 HTTPS 反向代理之后；TideMargin 在 HTTPS 下会自动给会话 Cookie 加 `Secure`。
- LDAP bind 密码、Prometheus 凭据只通过环境变量注入，不要写进 `capacity.yaml` 或数据库。
- 不要把 `tidemargin.db` 提交到仓库；它包含用户、会话和审计数据。
- 默认只读接入被监控系统；TideMargin 不执行扩容、缩容或删除操作。

## 已知边界

- `/api/auth/setup` 仅靠“用户表为空”保护；没有 setup token 或 loopback 限制。
- LDAP 目前只支持 `TIDEMARGIN_LDAP_ADMIN_USERS` 名单映射管理员，没有 group → role 映射。
- 没有内置速率限制；公网部署请在反向代理层加登录限流。
