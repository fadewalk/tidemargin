# 身份与权限

TideMargin 默认开启认证。只有显式跳过 `WithAuth` 的嵌入式用法才会进入无鉴权 demo 模式；正常二进制不会。

## 认证路径

### 本地账号

- 首次启动且用户表为空时，`/api/auth/status` 返回 `setupRequired: true` 与 `setupTokenRequired: true`。
- 第一个管理员通过 `/api/auth/setup` 创建，请求必须带 `setupToken`；接口只在用户表为空时可用。
- 令牌来源：`TIDEMARGIN_SETUP_TOKEN` / `-setup-token`；未配置时二进制会在首次启动且尚无账号时生成随机令牌并打印到启动日志（`setup token: ...`）。缺失或错误返回 `403 setup_token_invalid`，初始化完成后该入口自动关闭。
- 密码使用 bcrypt（cost 12）哈希，最少 10 位。
- 本地账号**不会**回退到 LDAP：本地用户名存在时，密码错误直接失败，避免目录故障时被误认证。

### LDAP / AD

- 服务账号 bind（可选）→ 按 filter 搜索唯一用户 → 用用户 DN 二次 bind 验证密码。
- 首次登录自动创建本地映射，默认 `viewer`；`TIDEMARGIN_LDAP_ADMIN_USERS` 中的用户名首次登录默认 `admin`。
- bind 密码只从环境变量读取，不写入 SQLite、镜像或 API。
- `TIDEMARGIN_LDAP_INSECURE_SKIP_VERIFY` 只用于实验环境；生产必须验证目录服务证书。

### 会话

| 项 | 行为 |
|---|---|
| Cookie | `tidemargin_session`，HttpOnly，SameSite=Lax |
| 默认有效期 | 12 小时 |
| 记住我 | 7 天 |
| Secure | 请求为 HTTPS 或 `X-Forwarded-Proto: https` 时自动加 |
| 撤销 | 停用账号、重置密码、注销都会撤销会话 |
| 存储 | 数据库只保存 token 的 SHA-256，不保存明文 token |

## RBAC

三个内置角色：

| 能力 | admin | editor | viewer |
|---|:---:|:---:|:---:|
| 查看总览 / 资源 / 评审 / 报告 | ✓ | ✓ | ✓ |
| 接入与修改数据源 | ✓ | ✓ | — |
| 新增与修改资源 | ✓ | ✓ | — |
| 修改实例设置 | ✓ | — | — |
| 创建、编辑、提交、执行评审 | ✓ | ✓ | — |
| 批准 / 拒绝评审 | ✓ | — | — |
| 用户与权限管理 | ✓ | — | — |
| 查看审计日志 | ✓ | — | — |

权限点：`view`、`sources:manage`、`resources:manage`、`settings:manage`、`users:manage`、`reviews:write`、`reviews:approve`、`audit:read`。

最后一个启用管理员不能被降级、停用或删除。这个约束在服务端校验，不依赖前端。

## 请求防护

- 所有写请求校验同源 `Origin`，降低 CSRF 风险。
- 默认不放开 CORS `*`；需要跨域时显式配置来源。
- 登录失败不区分“用户不存在”和“密码错误”的外部提示。
- 登录失败限流：同一账号 + 同一连接来源 IP（取 `RemoteAddr`，不信任可伪造的 `X-Forwarded-For`）在 5 分钟内失败 5 次后返回 `429` 与 `Retry-After`；成功登录只清该账号计数。计数在内存中，重启清空；位于反向代理后时退化为按账号限流。
- 审计表 append-only；当前没有删除接口。
- 评审状态变更通过状态机追加时间线，草稿编辑也会追加“更新评审草稿”，不会静默改写历史。

## 审计事件

以下动作写入 `audit_events`：

- 首次初始化、登录成功 / 失败、注销
- 用户创建、更新、停用、删除、密码重置
- 数据源 / 资源 / 设置变更
- 评审创建、更新、删除、提交、批准、拒绝、执行、撤回、重开

管理员可在“用户与权限 → 审计日志”查看，或调用 `GET /api/audit?limit=`。

## 密钥与凭据

| 凭据 | 存放位置 |
|---|---|
| 本地密码 | bcrypt hash，SQLite |
| 会话 token | SHA-256 hash，SQLite |
| LDAP bind 密码 | 环境变量 / Secret，不落库 |
| Prometheus 用户名密码 | 环境变量，数据库只存变量名 |
| K8s / 云 API 凭据 | 未来连接器通过环境变量或工作负载身份，不落库 |

## 部署边界

- **单租户**：当前不做多租户，不把不同组织放进同一实例。
- **只读优先**：不写被监控系统；评审执行不直接调用扩容 API。
- **最小权限**：Prometheus 只读账号；K8s 只读 ClusterRole；LDAP 只读查询账号。
- **首次初始化**：由一次性初始化令牌保护；仍建议先在受信网络完成初始化，并配合反向代理访问控制。
- **HTTPS**：生产必须由反向代理终止 TLS，并传递 `X-Forwarded-Proto`。

## 报告安全问题

不要开公开 issue。按仓库根目录 [SECURITY.md](https://github.com/fadewalk/tidemargin/blob/main/SECURITY.md) 的私下报告流程联系维护者。
