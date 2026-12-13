# 本地 Prometheus 演示栈

这个目录只用于本地演示：生成 30 天合成指标，回填到 Prometheus TSDB，再让 TideMargin 通过真实 `query_range` 读取。

## 1. 生成并回填

```bash
cd /path/to/capacity-tidemargin
python3 deploy/prometheus/gen_seed.py > /tmp/tidemargin-seed.om

# promtool 会按 2h 一个 block 写入；30 天约 360 个 block
promtool tsdb create-blocks-from openmetrics \
  /tmp/tidemargin-seed.om \
  /tmp/tidemargin-prom-data
```

## 2. 启动 Prometheus

```bash
prometheus \
  --config.file=deploy/prometheus/prometheus.yml \
  --storage.tsdb.path=/tmp/tidemargin-prom-data \
  --storage.tsdb.retention.time=90d \
  --web.listen-address=127.0.0.1:9090
```

验证：

```bash
curl -s 'http://127.0.0.1:9090/api/v1/query?query=tidemargin_k8s_namespace_cpu_ratio{namespace="payments-api"}' | head
```

> 瞬时查询只回看 5 分钟。如果刚回填完、当前整点还没有新样本，用 `query_range` 查最近 1 小时；TideMargin 用的是 range query。

## 3. 启动 TideMargin

```bash
./bin/tidemargin \
  -addr :8787 \
  -prometheus http://127.0.0.1:9090 \
  -refresh 30s
```

打开 `http://127.0.0.1:8787/sources`，应看到：

- `Prometheus（本地）` 状态 `ok`，覆盖 7 个资源；
- `示例资源目录` 覆盖剩余资源；
- 顶栏显示 `2 个数据源`。

## 指标

`gen_seed.py` 生成 7 条合成序列，均为 0–100 的百分比：

| 指标 | 绑定资源 |
|---|---|
| `tidemargin_k8s_namespace_cpu_ratio{cluster,namespace}` | payments-api / risk-scoring |
| `tidemargin_k8s_cluster_cpu_ratio{cluster}` | data-platform-k8s |
| `tidemargin_vm_cpu_ratio{instance}` | vm-pay-core-01 |
| `tidemargin_redis_memory_ratio{instance}` | redis-payments-cache |
| `tidemargin_mysql_disk_ratio{cluster}` | mysql-payments-core |
| `tidemargin_ceph_pool_ratio{cluster,pool}` | ceph-prod-cephfs |

数据是确定性的合成数据，不包含任何真实组织或个人信息。
