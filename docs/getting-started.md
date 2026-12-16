# 快速开始

目标：在本机启动 TideMargin，创建第一个管理员，并接入一个 Prometheus 数据源。

## 前置条件

- Go 1.22+
- Node.js 20+
- 可选：Docker、Prometheus

## 从源码启动

```bash
git clone https://github.com/fadewalk/tidemargin.git
cd tidemargin
make build
./bin/tidemargin
```

打开 `http://localhost:8787`。

首次启动会做三件事：

1. 在空数据库中导入 `capacity.example.yaml`，所以第一屏有 8 个示例资源，不是空壳。
2. 在启动日志里打印一次性初始化令牌：`first run: ... setup token: <随机令牌> ...`。
3. 引导创建第一个管理员账号，表单会要求填入这个令牌。也可以用 `TIDEMARGIN_SETUP_TOKEN=change-me ./bin/tidemargin` 预先指定。

::: tip 初始化受令牌保护
`/api/auth/setup` 只在用户表为空时可用，并且必须带正确令牌；初始化完成后该入口自动关闭。即便如此，仍建议先在受信网络完成初始化，生产环境前面加 HTTPS 反向代理。
:::

## 数据写到哪里

运行期事实源是 SQLite，默认 `./tidemargin.db`。`capacity.example.yaml` 只在空库时导入一次，之后修改 YAML 不会覆盖数据库。

指定监听地址和数据库路径：

```bash
./bin/tidemargin -addr :8787 -db ./data/tidemargin.db
```

从显式配置导入（仅空库）：

```bash
cp capacity.example.yaml capacity.yaml
# 编辑 sources[].url 与 resources[].query
./bin/tidemargin -addr :8787 -db ./tidemargin.db -config capacity.yaml
```

## 创建第一个管理员

打开页面后，填入启动日志里的初始化令牌（或 `TIDEMARGIN_SETUP_TOKEN` 指定的值），再填用户名、显示名和密码。密码至少 10 位，使用 bcrypt（cost 12）存储。

初始化完成后：

- 本地账号走 bcrypt 校验，不会回退到 LDAP。
- 所有写请求校验同源 Origin。
- 会话使用 HttpOnly Cookie，默认 12 小时；“记住 7 天”延长到 7 天。

## 接入 Prometheus

进入 **数据源 → 接入数据源**，填写：

| 字段 | 示例 |
|---|---|
| 名称 | `prod-prometheus` |
| 类型 | Prometheus / VictoriaMetrics |
| URL | `http://127.0.0.1:9090` |
| 超时 | `10s` |
| 用户名 / 密码 | 通过环境变量名引用，不落库 |

保存前可以点“测试连接”。保存后，资源绑定该数据源的 `sourceId`，后台会按刷新间隔重建快照。

## 本地 Prometheus 演示数据

最省事的是 Compose 一键 demo（自动回填 30 天合成指标 + 示例资源目录）：

```bash
docker compose -f docker-compose.demo.yml up -d --build
# 打开 http://127.0.0.1:8787，初始化令牌：tidemargin-demo
```

重置：`docker compose -f docker-compose.demo.yml down -v`。

也可以手动回填，仓库自带 30 天回填脚本和 Prometheus 配置：

```bash
python3 deploy/prometheus/gen_seed.py > /tmp/tidemargin-seed.om
promtool tsdb create-blocks-from openmetrics /tmp/tidemargin-seed.om /tmp/tidemargin-prom-data

prometheus \
  --config.file=deploy/prometheus/prometheus.yml \
  --storage.tsdb.path=/tmp/tidemargin-prom-data \
  --web.listen-address=127.0.0.1:9090
```

如果使用 Docker：

```bash
docker run --rm -p 9090:9090 \
  -v "$PWD/deploy/prometheus/prometheus.yml:/etc/prometheus/prometheus.yml:ro" \
  -v /tmp/tidemargin-prom-data:/prometheus \
  prom/prometheus
```

然后在 TideMargin 中把数据源 URL 指向 `http://host.docker.internal:9090`（macOS / Windows）或宿主机地址。

## 前后端分离开发

```bash
# terminal 1
go run ./cmd/tidemargin -addr :8787 -web ./web/dist

# terminal 2
cd web
npm install
npm run dev
# open http://localhost:5173
```

Vite 开发服务器默认代理 `/api` 到 `127.0.0.1:8787`。

## Docker

```bash
docker build -t tidemargin .
docker run --rm -p 8787:8787 -v tidemargin-data:/data tidemargin
```

镜像内数据库路径是 `/data/tidemargin.db`。生产部署见[部署](./deployment.md)。

## 下一步

- [部署到服务器](./deployment.md)：反向代理、LDAP、备份与升级。
- [理解数据模型](./data-model.md)：水位和余量怎么算。
- [API](./api.md)：自动化创建评审。
