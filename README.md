<div align="center">
  <img src="docs/public/logo.svg" width="76" alt="TideMargin logo">
  <h1>TideMargin</h1>
  <p><strong>容量评审，不是容量大盘。</strong></p>
  <p>把物理机、虚拟机、K8s、Redis、MySQL、Ceph 的容量放进同一套模型：<br>还能撑几天、谁负责、下一步做什么，并把这个判断变成可审批、可审计的评审记录。</p>

  <a href="https://fadewalk.github.io/tidemargin/">文档</a> · <a href="https://fadewalk.github.io/tidemargin/getting-started.html">快速开始</a> · <a href="https://fadewalk.github.io/tidemargin/architecture.html">架构</a> · <a href="https://github.com/fadewalk/tidemargin/releases">Releases</a> · <a href="README.en.md">English</a>
</div>

## 为什么是 TideMargin

`TideMargin` 取自 tide level 与 safety margin：潮位是当前水位，margin 是还能撑的余量。

容量管理最容易掉进的坑，是把“监控”当成“容量”：

- Prometheus 能告诉你 CPU 现在是 78%，但不告诉你这 78% 属于谁、还能撑几天、扩 40 个 Pod 够不够。
- 时序预测能算出“三周后到 90%”，但不告诉你“这周该不该批、批多少、批完谁复核”。
- K8s 工具只懂 K8s，DCIM 只懂机柜，FinOps 只懂账单；真实企业的容量是跨域的。

TideMargin 的判断是：**预测是商品，评审不是。** 产品重心放在四件事上：

1. **跨域归一**：计算、存储、缓存、数据库用同一套水位语言表达。
2. **余量优先**：主指标是“还能撑几天”，不是“使用率是多少”。
3. **证据链**：每个结论都能回到查询、时间窗、样本覆盖和阈值。
4. **评审闭环**：扩容、回收、迁移不是改一个 YAML，而是一份有审批、有影响、有复盘记录的评审。

## 架构

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/public/architecture-dark.svg">
  <source media="(prefers-color-scheme: light)" srcset="docs/public/architecture-light.svg">
  <img alt="TideMargin architecture: React SPA, Go API, auth and RBAC, review workflow, SQLite, connector registry, Prometheus" src="docs/public/architecture-light.svg" width="720">
</picture>

单二进制、前端内嵌、SQLite 起步。指标留在 Prometheus / VictoriaMetrics，TideMargin 保存资源目录、每日快照、评审、用户与审计；连接器由服务端 Descriptor 描述，前端动态渲染配置表单。

也可以打开[交互式架构图](https://fadewalk.github.io/tidemargin/architecture-explorer.html)，查看组件、依赖与源码证据。

## 它回答什么

| 问题 | 输出 |
|---|---|
| 还能撑几天？ | P95 水位 + 日均增速 + 安全余量 → `headroomDays` |
| 这个结论可信吗？ | 查询、窗口、步长、样本覆盖、阈值组成的 evidence |
| 谁负责？ | 跨域资源的 group / project / env / module / owner |
| 下一步做什么？ | 扩容 / 回收 / 迁移评审，带影响评估和审批时间线 |

## 当前能力

- **容量模型**：CPU、内存、磁盘、Redis、MySQL、Ceph、GPU、MQ、对象存储和自定义域。
- **历史快照**：每日聚合写入 SQLite，保留策略生效；趋势与预测使用历史数据，数据源抖动不丢证据。
- **任务与报告**：任务中心记录每日快照、每周周报、重试与手动运行；周报先归档再推送 Webhook，可下载历史 Markdown / HTML。
- **接入方式**：Prometheus / VictoriaMetrics 多源；SQLite 资源目录；Kubernetes、通用清单（CMDB）与 CSV 兜底导入，支持发现、全量同步与定时对账（上游消失标 `stale`），批量绑定指标源，字段映射式接入，不绑定厂商。
- **评审闭环**：`draft → pending → approved / rejected → executed`，状态变更落审计。
- **身份权限**：本地账号、LDAP / AD、HttpOnly 会话、`admin / editor / viewer` RBAC、用户与审计管理。
- **管理台**：总览、资源、评审、周报、数据源、设置、用户与权限，深浅主题。

## 快速开始

要求：Go 1.22+、Node 20+。

```bash
make build
./bin/tidemargin
# open http://localhost:8787
```

首次启动会用 `capacity.example.yaml` 初始化数据库与示例资源目录，并在启动日志里打印一次性初始化令牌（也可用 `TIDEMARGIN_SETUP_TOKEN` 预先指定），在浏览器填入令牌后创建第一个管理员。

Docker / 一键 demo：

```bash
docker build -t tidemargin .
docker run --rm -p 8787:8787 -v tidemargin-data:/data tidemargin

# 或者直接看效果：Prometheus 30 天合成数据 + TideMargin
docker compose -f docker-compose.demo.yml up -d --build
# 打开 http://127.0.0.1:8787，初始化令牌：tidemargin-demo
```

Kubernetes 使用 `deploy/helm/tidemargin`。更多配置、LDAP、反向代理、Helm 和备份见[部署文档](https://fadewalk.github.io/tidemargin/deployment.html)。

## 文档

| 文档 | 内容 |
|---|---|
| <a href="https://fadewalk.github.io/tidemargin/getting-started.html">快速开始</a> | 本地运行、首个管理员、Prometheus 演示数据 |
| <a href="https://fadewalk.github.io/tidemargin/architecture.html">架构</a> | 控制面、数据流、存储、连接器契约 |
| [数据模型](https://fadewalk.github.io/tidemargin/data-model.html) | Resource / Review / User / Evidence 与水位算法 |
| [数据源](https://fadewalk.github.io/tidemargin/data-sources.html) | 连接器元数据、scope、多源合并与失败降级 |
| [API](https://fadewalk.github.io/tidemargin/api.html) | 认证、资源、评审、连接器、用户与审计接口 |
| [身份与权限](https://fadewalk.github.io/tidemargin/security.html) | 本地账号、LDAP、RBAC、会话与审计 |
| [路线图](https://fadewalk.github.io/tidemargin/roadmap.html) | 已完成能力与下一阶段 |

## 版本与状态

版本以 Git tag 和 [GitHub Releases](https://github.com/fadewalk/tidemargin/releases) 为准；变更记录见 [CHANGELOG](CHANGELOG.md)。仓库不维护“README 版本号”。

## 安全与许可

生产部署请在前面加 HTTPS 反向代理；首次初始化受一次性令牌保护。安全问题请按 [SECURITY.md](SECURITY.md) 私下报告，不要直接开公开 issue。

Apache-2.0，见 [LICENSE](LICENSE)。
