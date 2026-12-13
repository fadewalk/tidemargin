package live

import "time"

// Binding maps one Waterline resource to one metric query. Inventory
// (nameplate, owner, org) comes from the resource catalog; only the usage
// signal comes from the metrics source. That separation is what lets the same
// resource be fed by Prometheus, VictoriaMetrics or a cloud monitor.
type Binding struct {
	ResourceID string
	Query      string
	Window     time.Duration
	Step       time.Duration
}

var Bindings = []Binding{
	{
		ResourceID: "payments-api",
		Query:      `waterline_k8s_namespace_cpu_ratio{cluster="prod-payments-k8s",namespace="payments-api"}`,
	},
	{
		ResourceID: "risk-scoring",
		Query:      `waterline_k8s_namespace_cpu_ratio{cluster="prod-payments-k8s",namespace="risk-scoring"}`,
	},
	{
		ResourceID: "data-platform-k8s",
		Query:      `waterline_k8s_cluster_cpu_ratio{cluster="data-platform-k8s"}`,
	},
	{
		ResourceID: "vm-pay-core-01",
		Query:      `waterline_vm_cpu_ratio{instance="vm-pay-core-01"}`,
	},
	{
		ResourceID: "redis-payments-cache",
		Query:      `waterline_redis_memory_ratio{instance="redis-payments-cache"}`,
	},
	{
		ResourceID: "mysql-payments-core",
		Query:      `waterline_mysql_disk_ratio{cluster="mysql-payments-core"}`,
	},
	{
		ResourceID: "ceph-prod-cephfs",
		Query:      `waterline_ceph_pool_ratio{cluster="ceph-prod",pool="cephfs"}`,
	},
}
