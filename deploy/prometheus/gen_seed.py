#!/usr/bin/env python3
"""Generate deterministic OpenMetrics for the local Prometheus demo.

The data is synthetic and generic. It exists so the Prometheus connector can be
exercised without touching a real environment.

Usage:
    python3 deploy/prometheus/gen_seed.py > /tmp/tidemargin-seed.om
    promtool tsdb create-blocks-from openmetrics /tmp/tidemargin-seed.om /tmp/tidemargin-prom-data
"""
from __future__ import annotations

import datetime as dt
import math

# 30 days, hourly, ending at the current whole hour (UTC).
end = dt.datetime.now(dt.timezone.utc).replace(minute=0, second=0, microsecond=0)
start = end - dt.timedelta(days=30)

# metric, labels, day-0 value, percentage points/day, daily amplitude
SERIES = [
    ("tidemargin_k8s_namespace_cpu_ratio",
     {"cluster": "prod-payments-k8s", "namespace": "payments-api"}, 60.0, 0.85, 2.2),
    ("tidemargin_k8s_namespace_cpu_ratio",
     {"cluster": "prod-payments-k8s", "namespace": "risk-scoring"}, 33.0, 0.02, 1.2),
    ("tidemargin_k8s_cluster_cpu_ratio",
     {"cluster": "data-platform-k8s"}, 70.0, 0.44, 3.0),
    ("tidemargin_vm_cpu_ratio",
     {"instance": "vm-pay-core-01"}, 80.0, 0.32, 1.4),
    ("tidemargin_redis_memory_ratio",
     {"instance": "redis-payments-cache"}, 75.0, 0.49, 3.2),
    ("tidemargin_mysql_disk_ratio",
     {"cluster": "mysql-payments-core"}, 78.0, 0.30, 1.6),
    ("tidemargin_ceph_pool_ratio",
     {"cluster": "ceph-prod", "pool": "cephfs"}, 78.0, 0.30, 2.0),
]


def labels(values: dict[str, str]) -> str:
    inner = ",".join(f'{k}="{v}"' for k, v in sorted(values.items()))
    return "{" + inner + "}"


def main() -> None:
    hours = int((end - start).total_seconds() // 3600)
    for metric, label_set, base, trend, amp in SERIES:
        print(f"# TYPE {metric} gauge")
        for i in range(hours + 1):
            ts = start + dt.timedelta(hours=i)
            day = i / 24.0
            # A daily load curve plus a slow drift. P95 of the day lands near
            # the peak, which is what a capacity reviewer cares about.
            daily = amp * math.sin(2 * math.pi * (i % 24) / 24.0 - math.pi / 3)
            drift = 0.4 * math.sin(i / 37.0)
            value = max(0.5, min(99.5, base + trend * day + daily + drift))
            print(f"{metric}{labels(label_set)} {value:.2f} {int(ts.timestamp())}")
    print("# EOF")


if __name__ == "__main__":
    main()
