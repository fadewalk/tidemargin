# 部署

TideMargin 是一个 Go 单二进制，前端通过 `go:embed` 打包进去；默认使用 SQLite。最小部署只需要一个二进制、一个可写目录和一个反向代理。

## 生产检查清单

- [ ] 用初始化令牌（`TIDEMARGIN_SETUP_TOKEN` 或启动日志随机令牌）完成首个管理员初始化；完成后入口自动关闭。
- [ ] 前面加 HTTPS 反向代理，并传递 `X-Forwarded-Proto: https`。
- [ ] 数据目录只对运行用户可写，定期备份。
- [ ] LDAP bind 密码通过环境变量或 Secret 注入，不写入镜像和数据库。
- [ ] 数据源使用只读账号；Prometheus 只读、K8s 只读 ClusterRole。
- [ ] 监控 `/api/health` 与 `/metrics`。
- [ ] 先在一台实例验证升级，再滚动替换。

## 二进制部署

```bash
make build
install -m 0755 bin/tidemargin /usr/local/bin/tidemargin
install -d -m 0750 /var/lib/tidemargin
```

启动：

```bash
TIDEMARGIN_DB=/var/lib/tidemargin/tidemargin.db \
  /usr/local/bin/tidemargin -addr 127.0.0.1:8787
```

建议只监听 loopback，由反向代理对外提供 TLS。

### systemd

```ini
[Unit]
Description=TideMargin capacity review
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=tidemargin
Group=tidemargin
Environment=TIDEMARGIN_DB=/var/lib/tidemargin/tidemargin.db
ExecStart=/usr/local/bin/tidemargin -addr 127.0.0.1:8787
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/var/lib/tidemargin

[Install]
WantedBy=multi-user.target
```

```bash
useradd --system --home /var/lib/tidemargin --shell /usr/sbin/nologin tidemargin
chown -R tidemargin:tidemargin /var/lib/tidemargin
systemctl daemon-reload
systemctl enable --now tidemargin
```

## Docker

```bash
docker build -t tidemargin .
docker run -d --name tidemargin \
  -p 127.0.0.1:8787:8787 \
  -v tidemargin-data:/data \
  -e TZ=Asia/Shanghai \
  -e TIDEMARGIN_LDAP_URL='ldaps://ldap.example.com:636' \
  -e TIDEMARGIN_LDAP_BIND_DN='cn=tidemargin,ou=services,dc=example,dc=com' \
  -e TIDEMARGIN_LDAP_BIND_PASSWORD='***' \
  -e TIDEMARGIN_LDAP_BASE_DN='ou=people,dc=example,dc=com' \
  tidemargin
```

也可以直接使用发布镜像 `ghcr.io/fadewalk/tidemargin:<tag>`（多架构 amd64 / arm64）或仓库根目录的 `docker-compose.yml`。镜像内数据库路径为 `/data/tidemargin.db`，以 uid/gid `10001` 运行，带 `/api/health` 健康检查，支持只读根文件系统（数据写 `/data`，临时目录 `/tmp`）。

### 一键 demo

```bash
docker compose -f docker-compose.demo.yml up -d --build
# 打开 http://127.0.0.1:8787，初始化令牌：tidemargin-demo
```

这条命令会启动 Prometheus（自动回填 30 天合成指标）、执行回填的 seed 容器和 TideMargin，并导入 `deploy/demo/capacity.demo.yaml` 示例资源目录；仅绑定 `127.0.0.1`。重置用 `docker compose -f docker-compose.demo.yml down -v`。

构建时通过 `GOPROXY` 构建参数拉取 Go 模块（默认 `proxy.golang.org`）；如果拉取缓慢，可以在命令前加 `GOPROXY=https://goproxy.cn,direct`。

镜像默认 `TZ=Asia/Shanghai`。**如果部署在别的时区，一定要显式改 `TZ`**：快照 02:00、周报小时都按容器时钟执行，不设 `TZ` 的容器跑在 UTC，会整体偏移 8 小时。`GET /api/health` 返回的 `timezone`、`timezoneOffsetMinutes` 与 `timezoneId`（即 `TZ` 值）就是当前进程实际使用的时区，可在页面右下角版本号旁的请求里核对。

## Kubernetes（Helm）

```bash
helm install tidemargin ./deploy/helm/tidemargin \
  --namespace tidemargin --create-namespace
kubectl -n tidemargin port-forward svc/tidemargin 8787:8787
```

Chart 默认值面向单实例：`replicaCount: 1`、`strategy: Recreate`、1Gi PVC 挂到 `/data`、镜像 `ghcr.io/fadewalk/tidemargin:<appVersion>`、非 root（uid/gid/fsGroup `10001`）、只读根文件系统、`/api/health` 存活与就绪探针、`TZ=Asia/Shanghai`。SQLite 是单写者，除非你确认共享卷的 SQLite 锁行为，不要直接调大副本数。

- **初始化令牌**：在 Pod 日志里查看 `kubectl -n tidemargin logs deploy/tidemargin | grep -i "setup token"`，或在 values 里设置 `env.TIDEMARGIN_SETUP_TOKEN` 预先指定。
- **凭据**：Prometheus / LDAP 密码用 `extraEnv`（`valueFrom.secretKeyRef`）或 `extraEnvFrom`（`secretRef`）注入，不要把密码写进 values 明文。
- **Ingress**：`ingress.enabled=true`，按需配置 `ingress.className`、`annotations`、`hosts` 与 `tls`。
- 已有 PVC 用 `persistence.existingClaim`；关闭持久化用 `persistence.enabled=false`（数据随 Pod 丢失）。完整参数见 `deploy/helm/tidemargin/README.md` 与 `values.yaml`。

## 环境变量

| 变量 | 默认值 | 说明 |
|---|---|---|
| `TZ` | `Asia/Shanghai`（镜像内） | 调度时区；容器务必显式设置 |
| `TIDEMARGIN_DB` | `tidemargin.db` | SQLite 文件路径；`:memory:` 仅用于测试 |
| `TIDEMARGIN_CONFIG` | 空 | 可选 YAML 导入路径，仅空库时生效 |
| `TIDEMARGIN_SETUP_TOKEN` | 空 | 首次初始化令牌；为空时启动时生成随机令牌并打印到日志 |
| `TIDEMARGIN_PROMETHEUS` | 空 | 已弃用，改在管理台配置数据源 |
| `TIDEMARGIN_LDAP_URL` | 空 | 例如 `ldaps://ldap.example.com:636` |
| `TIDEMARGIN_LDAP_BIND_DN` | 空 | 服务账号 DN；为空时直接用户 bind |
| `TIDEMARGIN_LDAP_BIND_PASSWORD` | 空 | 服务账号密码，建议用 Secret 注入 |
| `TIDEMARGIN_LDAP_BASE_DN` | 空 | 用户搜索 base |
| `TIDEMARGIN_LDAP_USER_FILTER` | `(uid={username})` | 用户过滤器，`{username}` 会被转义 |
| `TIDEMARGIN_LDAP_DISPLAY_ATTR` | `cn` | 显示名属性 |
| `TIDEMARGIN_LDAP_EMAIL_ATTR` | `mail` | 邮箱属性 |
| `TIDEMARGIN_LDAP_ADMIN_USERS` | 空 | 逗号分隔；首次登录映射为 admin |
| `TIDEMARGIN_LDAP_START_TLS` | `false` | 对 `ldap://` 连接升级 StartTLS |
| `TIDEMARGIN_LDAP_INSECURE_SKIP_VERIFY` | `false` | 仅实验环境，生产禁用 |
| `TIDEMARGIN_LDAP_TIMEOUT` | `8s` | LDAP 连接与查询超时 |

连接器配置里的 `usernameEnv` / `passwordEnv` 指向这些环境变量名，数据库只保存变量名，不保存值。

命令行参数：

| 参数 | 默认值 | 说明 |
|---|---|---|
| `-addr` | `:8787` | 监听地址 |
| `-db` | `TIDEMARGIN_DB` 或 `tidemargin.db` | SQLite 路径 |
| `-config` | `TIDEMARGIN_CONFIG` | 空库导入 YAML |
| `-refresh` | `0` | 覆盖设置中的刷新间隔；0 表示使用设置 |
| `-setup-token` | `TIDEMARGIN_SETUP_TOKEN` | 首次初始化令牌；空值时自动生成并打印 |
| `-web` | 空 | 从磁盘目录提供前端，开发用 |

## LDAP / AD

```bash
export TIDEMARGIN_LDAP_URL='ldaps://ldap.example.com:636'
export TIDEMARGIN_LDAP_BIND_DN='cn=tidemargin,ou=services,dc=example,dc=com'
export TIDEMARGIN_LDAP_BIND_PASSWORD='***'
export TIDEMARGIN_LDAP_BASE_DN='ou=people,dc=example,dc=com'
export TIDEMARGIN_LDAP_USER_FILTER='(sAMAccountName={username})'
export TIDEMARGIN_LDAP_DISPLAY_ATTR='displayName'
export TIDEMARGIN_LDAP_EMAIL_ATTR='mail'
export TIDEMARGIN_LDAP_ADMIN_USERS='alice,bob'
```

流程：服务账号 bind → 按 filter 搜索唯一用户 → 用该用户 DN 和登录密码二次 bind。首次登录自动创建本地映射，默认 `viewer`；管理员名单中的用户默认 `admin`。后续角色在“用户与权限”页调整。

本地账号不会回退到 LDAP：如果用户名在本地存在，密码错误就是失败，不会拿同一个密码去目录服务再试一次。

## 反向代理

### Caddy

```caddyfile
capacity.example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:8787 {
        header_up X-Forwarded-Proto {scheme}
    }
}
```

Caddy 自动申请 TLS 证书。TideMargin 根据 `X-Forwarded-Proto: https` 给会话 Cookie 加 `Secure`。

### Nginx

```nginx
server {
    listen 443 ssl http2;
    server_name capacity.example.com;

    ssl_certificate     /etc/letsencrypt/live/capacity.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/capacity.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8787;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_http_version 1.1;
    }
}
```

不要把管理台直接暴露在公网明文 HTTP 上。

## 备份

SQLite 使用 WAL。运行中不要只 `cp` 主文件，优先用 SQLite 在线备份：

```bash
sqlite3 /var/lib/tidemargin/tidemargin.db \
  ".backup '/var/backups/tidemargin-$(date +%F).db'"
```

或者停服务后复制 `tidemargin.db`。备份应包含数据库文件；前端和二进制可从 Release 重新获取。

恢复：

```bash
systemctl stop tidemargin
cp /var/backups/tidemargin-2026-12-13.db /var/lib/tidemargin/tidemargin.db
chown tidemargin:tidemargin /var/lib/tidemargin/tidemargin.db
systemctl start tidemargin
```

## 升级

1. 备份数据库。
2. 替换二进制或镜像。
3. 重启进程；启动时自动执行 schema 迁移。
4. 检查 `/api/health`、登录、数据源健康和一条评审详情。

```bash
curl -fsS http://127.0.0.1:8787/api/health | jq
```

回滚时同时恢复旧二进制和升级前备份；不要只回滚二进制而保留新 schema。

## 可观测性

- `/api/health`：进程、存储、数据源数量、版本。
- `/metrics`：TideMargin 自身 Prometheus 指标，可被抓取。
- 日志：标准输出；反向代理访问日志保留在代理层。
- 审计：登录、用户变更、评审状态变更在管理台“审计日志”查看。
