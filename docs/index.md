---
layout: home
title: 容量评审，不是容量大盘

hero:
  name: TideMargin
  text: 容量评审，不是容量大盘
  tagline: 统一水位、余量天数、证据链与审批闭环。回答“还能撑几天、谁负责、下一步做什么”。
  image:
    src: /screenshots/overview.png
    alt: TideMargin 容量总览
  actions:
    - theme: brand
      text: 快速开始
      link: /getting-started
    - theme: alt
      text: 看架构
      link: /architecture

features:
  - icon: 🌊
    title: 跨域统一水位
    details: 物理机、虚拟机、K8s、Redis、MySQL、Ceph 用同一套 Resource 模型表达，不再按工具切裂容量视图。
  - icon: ⏳
    title: 余量优先
    details: P95 水位、日均增速和安全余量共同推导 headroomDays。比“当前 78%”更接近决策。
  - icon: 🔍
    title: 证据可复算
    details: 每个结论保留查询、窗口、步长、样本覆盖和阈值，能回到原始指标核对。
  - icon: 🗂️
    title: 快照留证
    details: 每日聚合写入 resource_snapshots，保留策略生效；趋势与预测使用历史数据，数据源抖动不丢证据。
  - icon: 🗓️
    title: 任务与报告
    details: 每日快照任务有状态、重试和运行历史；周报按 ISO 周生成，可导出 Markdown 或独立 HTML。
  - icon: ✅
    title: 评审闭环
    details: 扩容、回收、迁移走 draft → pending → approved / rejected → executed，全程留痕。
  - icon: 🔐
    title: 身份与权限
    details: 本地账号、LDAP / AD、HttpOnly 会话、三角色 RBAC、用户管理与审计日志。
  - icon: 🔌
    title: 元数据驱动接入
    details: Connector Descriptor 描述能力、配置字段和 scope，前端动态渲染表单；新增连接器不需要新页面。
---

<div class="tm-strip">
  <a href="./getting-started.html"><strong>5 分钟跑起来</strong><span>单二进制、SQLite、示例资源目录</span></a>
  <a href="./architecture.html"><strong>看懂控制面</strong><span>SPA、API、认证、评审、连接器与存储</span></a>
  <a href="./api.html"><strong>接入与自动化</strong><span>认证、资源、评审、用户与审计 API</span></a>
</div>

## 从哪里开始

TideMargin 不是一个更大的监控面板。它把容量判断写成一份能被审阅的记录：**资源是谁的、证据是什么、准备做什么、谁批准、什么时候执行**。

如果你第一次接触这个项目，按这个顺序读：

1. [快速开始](./getting-started.md)：本地跑起来，创建管理员，接入一个 Prometheus。
2. [架构](./architecture.md)：理解为什么资源目录和指标是两条线。
3. [数据模型](./data-model.md)：看水位、余量和证据链怎么算。
4. [API](./api.md)：把评审接进现有变更流程。

> 当前仓库处于活跃开发阶段。版本以 Git tag 和 GitHub Releases 为准，不在文档里维护“最新版本号”。
