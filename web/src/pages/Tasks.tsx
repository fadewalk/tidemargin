import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { CalendarClock, CheckCircle2, Clock3, FileText, ListChecks, Play, RefreshCw, XCircle } from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import { useInstance } from "../instance";
import type { TaskRun, TaskStatus } from "../types";
import { Badge, EmptyState, StatTile, useToast } from "../components/ui";

const statusLabel: Record<TaskStatus, string> = {
  running: "运行中",
  success: "成功",
  failed: "失败",
};

function statusTone(status: TaskStatus): "green" | "red" | "amber" {
  if (status === "success") return "green";
  if (status === "failed") return "red";
  return "amber";
}

function triggerLabel(trigger: string) {
  return trigger === "scheduler" ? "定时调度" : "手动运行";
}

function formatTime(value?: string) {
  if (!value) return "—";
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString("zh-CN");
}

function formatDuration(ms: number) {
  if (!ms) return "—";
  return ms < 1000 ? `${ms} ms` : `${(ms / 1000).toFixed(1)} s`;
}

function formatHour(hour: number) {
  return `${String(hour).padStart(2, "0")}:00`;
}

function taskLabel(kind: string) {
  if (kind === "report_weekly") return "每周容量周报";
  if (kind === "snapshot_daily") return "每日容量快照";
  if (kind === "inventory_sync") return "清单定时同步";
  return kind;
}

export function Tasks() {
  const toast = useToast();
  const { can } = useAuth();
  const { settings } = useInstance();
  const [runs, setRuns] = useState<TaskRun[]>([]);
  const [loading, setLoading] = useState(true);
  const [running, setRunning] = useState(false);

  const load = useCallback(async () => {
    try {
      setRuns(await api.tasks());
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    void load();
  }, [load]);

  const runNow = async () => {
    setRunning(true);
    try {
      const run = await api.runTask("snapshot_daily");
      toast(run.status === "success" ? "快照任务已完成" : "任务已结束，请查看运行记录", run.status === "success" ? "success" : "info");
      await load();
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setRunning(false);
    }
  };

  const latest = runs[0] ?? null;
  const lastSuccess = runs.find((run) => run.status === "success") ?? null;
  const canRun = can("resources:manage");

  return (
    <div>
      <div className="page-head">
        <div>
          <div className="eyebrow">Operations</div>
          <h1 className="page-title">任务中心</h1>
          <p className="page-sub">
            每日快照、每周周报、重试与运行审计。任务按服务器本地时间调度，手动运行和定时运行走同一条链路。
          </p>
        </div>
        {canRun && (
          <button className="btn btn-primary" onClick={runNow} disabled={running}>
            {running ? <RefreshCw size={14} className="spin" /> : <Play size={14} />}
            {running ? "运行中…" : "立即运行快照"}
          </button>
        )}
      </div>

      <div className="stat-row">
        <StatTile
          label="每日快照"
          value={formatHour(settings?.snapshotHour ?? 2)}
          unit="本地"
          hint="刷新所有数据源并写入当天快照"
          tone="accent"
          icon={<CalendarClock size={15} />}
        />
        <StatTile
          label="每周周报"
          value={formatHour(settings?.reportHour ?? 8)}
          unit="本周内"
          hint={settings?.weeklyReportEnabled === false ? "自动生成已关闭，可手动运行" : "周一之后到点即补跑，每周只成功一次"}
          tone="violet"
          icon={<FileText size={15} />}
        />
        <StatTile
          label="最近一次"
          value={latest ? statusLabel[latest.status] : "未运行"}
          hint={latest ? `${triggerLabel(latest.trigger)} · ${formatTime(latest.startedAt)}` : "还没有运行记录"}
          tone={latest ? statusTone(latest.status) : "accent"}
          icon={latest?.status === "success" ? <CheckCircle2 size={15} /> : latest?.status === "failed" ? <XCircle size={15} /> : <Clock3 size={15} />}
        />
        <StatTile
          label="快照保留"
          value={String(settings?.retentionDays ?? 90)}
          unit="天"
          hint="过期日期在写入事务中清理"
          tone="violet"
          icon={<ListChecks size={15} />}
        />
      </div>

      <section className="card section-gap">
        <div className="card-head">
          <div>
            <div className="card-title">运行历史</div>
            <div className="card-sub">最多加载最近 50 次；保留最近 {settings?.taskHistoryLimit ?? 500} 条运行记录（可在设置中调整），失败的定时任务会重试 3 次。</div>
          </div>
          <button className="icon-btn" onClick={() => void load()} title="刷新运行历史" aria-label="刷新运行历史">
            <RefreshCw size={14} />
          </button>
        </div>
        <div className="card-body">
          {loading ? (
            <div className="loading">读取任务记录…</div>
          ) : runs.length === 0 ? (
            <EmptyState
              icon={<ListChecks size={28} />}
              title="还没有任务记录"
              description="到达每日 02:00 会自动运行；也可以先手动运行一次，确认采集链路和快照写入正常。"
              action={canRun ? <button className="btn btn-primary" onClick={runNow} disabled={running}><Play size={14} />立即运行</button> : undefined}
            />
          ) : (
            <>
              <table className="table">
                <thead>
                  <tr>
                    <th>任务</th>
                    <th>触发</th>
                    <th>状态</th>
                    <th>开始时间</th>
                    <th>耗时</th>
                    <th>资源</th>
                    <th>说明</th>
                  </tr>
                </thead>
                <tbody>
                  {runs.map((run) => (
                    <tr key={run.id}>
                      <td>
                        <div className="cell-main">{taskLabel(run.kind)}</div>
                        <div className="cell-sub mono">{run.id}</div>
                      </td>
                      <td className="muted">{triggerLabel(run.trigger)}</td>
                      <td><Badge tone={statusTone(run.status)}>{statusLabel[run.status]}</Badge></td>
                      <td className="mono small">{formatTime(run.startedAt)}</td>
                      <td className="mono small">{formatDuration(run.durationMs)}</td>
                      <td className="mono">{run.resources || "—"}</td>
                      <td className="small muted" style={{ maxWidth: 380 }}>{run.message || "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
              <div className="small muted-2" style={{ marginTop: 12 }}>
                最近一次成功：{lastSuccess ? formatTime(lastSuccess.startedAt) : "暂无"} · 调度时间按服务器本地时区计算。
              </div>
            </>
          )}
        </div>
      </section>

      <div className="notice">
        <CalendarClock size={15} />
        <div>
          <b>调度规则</b>
          <span>快照任务在服务启动后若当天还没有成功记录会补跑一次，之后每天按设置时间运行。周报在同一 ISO 周内到达设定时间即生成归档（周一未运行、周中重启也会补上），同一周不会重复成功执行；Webhook 失败重试 3 次。调度按服务器本地时区计算，时区可通过容器 TZ 指定。</span>
        </div>
        {can("settings:manage") && <Link className="card-link" to="/settings">调整实例设置</Link>}
      </div>
    </div>
  );
}
