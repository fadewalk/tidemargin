import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  Clock3,
  KeyRound,
  Pencil,
  Plus,
  ShieldCheck,
  Trash2,
  UserRound,
  UsersRound,
} from "lucide-react";
import { api } from "../api";
import { useAuth } from "../auth";
import { UserForm, PasswordForm } from "../components/UserForm";
import {
  Badge,
  ConfirmDialog,
  EmptyState,
  IconButton,
  Segmented,
  Skeleton,
  StatTile,
  Switch,
  useToast,
} from "../components/ui";
import type { AuditEvent, Role, User } from "../types";
import { formatDateTime } from "../format";

type Tab = "users" | "roles" | "audit";

const roleLabel: Record<Role, string> = { admin: "管理员", editor: "编辑者", viewer: "只读" };
const roleTone: Record<Role, "violet" | "accent" | "neutral"> = { admin: "violet", editor: "accent", viewer: "neutral" };

const actionLabel: Record<string, string> = {
  "auth.setup": "初始化实例",
  "auth.login": "登录成功",
  "auth.login_failed": "登录失败",
  "auth.provision": "LDAP 首次落库",
  "user.create": "创建账号",
  "user.update": "更新账号",
  "user.password_reset": "重置密码",
  "user.delete": "删除账号",
};

const roleCards = [
  {
    role: "管理员" as const,
    code: "admin",
    copy: "实例的唯一所有者角色。适合平台负责人和审计人员，人数应保持克制。",
    permissions: ["查看全部容量数据", "接入/编辑数据源", "维护资源目录与阈值", "实例设置与缓存刷新", "创建、停用、删除账号", "查看审计日志", "审批容量评审"],
  },
  {
    role: "编辑者" as const,
    code: "editor",
    copy: "日常容量运营角色。可以维护事实源和资源目录，但不能改动访问控制。",
    permissions: ["查看全部容量数据", "接入/编辑数据源", "维护资源目录与阈值", "发起容量评审", "导出容量报告"],
  },
  {
    role: "只读" as const,
    code: "viewer",
    copy: "默认角色。适合业务负责人、财务和需要看水位但不改配置的同事。",
    permissions: ["查看总览与资源水位", "查看资源详情与证据链", "查看评审与容量报告", "执行 What-if 推演"],
  },
];

function initials(user: User) {
  const value = (user.displayName || user.username).trim();
  if (!value) return "?";
  if (/[\u3400-\u9fff]/.test(value)) return value.slice(0, 1);
  const parts = value.split(/\s+/);
  if (parts.length > 1) return `${parts[0][0]}${parts[1][0]}`.toUpperCase();
  return value.slice(0, 2).toUpperCase();
}

export function Users() {
  const toast = useToast();
  const { user: me } = useAuth();
  const [users, setUsers] = useState<User[]>([]);
  const [audit, setAudit] = useState<AuditEvent[]>([]);
  const [tab, setTab] = useState<Tab>("users");
  const [loading, setLoading] = useState(true);
  const [formOpen, setFormOpen] = useState(false);
  const [editing, setEditing] = useState<User | null>(null);
  const [resetting, setResetting] = useState<User | null>(null);
  const [deleting, setDeleting] = useState<User | null>(null);
  const [deleteBusy, setDeleteBusy] = useState(false);
  const [toggleBusy, setToggleBusy] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [nextUsers, nextAudit] = await Promise.all([api.users(), api.audit(120)]);
      setUsers(nextUsers);
      setAudit(nextAudit);
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setLoading(false);
    }
  }, [toast]);

  useEffect(() => {
    void load();
  }, [load]);

  const stats = useMemo(() => ({
    total: users.length,
    admins: users.filter((user) => user.role === "admin" && user.enabled).length,
    ldap: users.filter((user) => user.source === "ldap").length,
    active: users.filter((user) => user.enabled).length,
  }), [users]);

  const toggle = async (user: User, enabled: boolean) => {
    setToggleBusy(user.id);
    try {
      await api.updateUser(user.id, {
        displayName: user.displayName, email: user.email ?? "", role: user.role, enabled,
      });
      await load();
      toast(enabled ? `已启用「${user.username}」` : `已停用「${user.username}」，会话已撤销`, "success");
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setToggleBusy("");
    }
  };

  const remove = async () => {
    if (!deleting) return;
    setDeleteBusy(true);
    try {
      await api.deleteUser(deleting.id);
      await load();
      toast(`已删除账号「${deleting.username}」`, "success");
      setDeleting(null);
    } catch (err) {
      toast(err instanceof Error ? err.message : String(err), "error");
    } finally {
      setDeleteBusy(false);
    }
  };

  return (
    <>
      <div className="page-head">
        <div>
          <div className="eyebrow">Identity & Access</div>
          <h1 className="page-title">访问控制</h1>
          <p className="page-sub">
            本地账号和 LDAP 账号共用一套角色矩阵。权限在服务端校验，前端只负责把不该出现的操作藏起来。
          </p>
        </div>
        <button className="btn btn-primary" onClick={() => { setEditing(null); setFormOpen(true); }}>
          <Plus size={14} /> 新建账号
        </button>
      </div>

      <div className="stat-row">
        <StatTile label="账号总数" value={String(stats.total)} hint="本地 + LDAP" icon={<UsersRound size={15} />} />
        <StatTile label="启用账号" value={String(stats.active)} tone="green" hint="可正常登录" icon={<ShieldCheck size={15} />} />
        <StatTile label="管理员" value={String(stats.admins)} tone="violet" hint="至少保留一个启用的管理员" icon={<UserRound size={15} />} />
        <StatTile label="LDAP 账号" value={String(stats.ldap)} tone="accent" hint="首次登录自动落库" icon={<Activity size={15} />} />
      </div>

      <div className="toolbar toolbar-split">
        <Segmented
          value={tab}
          onChange={setTab}
          options={[
            { value: "users", label: "账号" },
            { value: "roles", label: "角色矩阵" },
            { value: "audit", label: "审计日志" },
          ]}
        />
        <span className="small muted-2">
          {tab === "users" ? "停用和删除会立即撤销会话" : tab === "roles" ? "三个角色，覆盖容量运营的常见分工" : "最近 120 条身份与访问事件"}
        </span>
      </div>

      {tab === "users" && (
        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">账号目录</div>
              <div className="card-sub">本地密码使用 bcrypt 哈希；LDAP 密码从不进入 TideMargin</div>
            </div>
            <Badge tone="accent" subtle>{users.length} 个账号</Badge>
          </div>
          <div className="card-body table-wrap">
            {loading ? (
              <Skeleton lines={5} />
            ) : users.length === 0 ? (
              <EmptyState icon={<UsersRound size={26} />} title="还没有账号" description="创建第一个本地账号，或启用 LDAP 让目录用户首次登录时自动落库。" />
            ) : (
              <table className="table user-table">
                <thead>
                  <tr>
                    <th>账号</th>
                    <th>角色</th>
                    <th>来源</th>
                    <th>最近登录</th>
                    <th>状态</th>
                    <th>操作</th>
                  </tr>
                </thead>
                <tbody>
                  {users.map((user) => {
                    const self = me?.id === user.id;
                    return (
                      <tr key={user.id}>
                        <td>
                          <div className="user-cell">
                            <span className={`user-avatar role-${user.role}`}>{initials(user)}</span>
                            <div>
                              <div className="cell-main">{user.displayName || user.username}{self && <span className="self-tag">你</span>}</div>
                              <div className="cell-sub">@{user.username}{user.email ? ` · ${user.email}` : ""}</div>
                            </div>
                          </div>
                        </td>
                        <td><Badge tone={roleTone[user.role]}>{roleLabel[user.role]}</Badge></td>
                        <td>
                          <span className={`source-dot ${user.source}`} />
                          {user.source === "ldap" ? "LDAP" : "本地"}
                        </td>
                        <td className="muted small">{user.lastLoginAt ? formatDateTime(user.lastLoginAt) : "从未登录"}</td>
                        <td>
                          <div className="switch-inline">
                            <Switch
                              checked={user.enabled}
                              onChange={(next) => toggle(user, next)}
                              label=""
                            />
                            <span className={user.enabled ? "text-green" : "muted-2"}>{user.enabled ? "启用" : "停用"}</span>
                          </div>
                        </td>
                        <td>
                          <div className="row-actions">
                            <IconButton label="编辑账号" onClick={() => { setEditing(user); setFormOpen(true); }}>
                              <Pencil size={14} />
                            </IconButton>
                            {user.source === "local" && (
                              <IconButton label="重置密码" onClick={() => setResetting(user)}>
                                <KeyRound size={14} />
                              </IconButton>
                            )}
                            <IconButton label={self ? "不能删除当前登录账号" : "删除账号"} danger disabled={self} onClick={() => setDeleting(user)}>
                              <Trash2 size={14} />
                            </IconButton>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            )}
          </div>
        </section>
      )}

      {tab === "roles" && (
        <div className="role-card-grid">
          {roleCards.map((card) => (
            <section className="card role-card" key={card.code}>
              <div className="role-card-head">
                <div>
                  <div className="card-title">{card.role}</div>
                  <code>{card.code}</code>
                </div>
                <Badge tone={roleTone[card.code as Role]}>{users.filter((user) => user.role === card.code).length} 人</Badge>
              </div>
              <p>{card.copy}</p>
              <div className="role-perm-list">
                {card.permissions.map((permission) => (
                  <span key={permission}><ShieldCheck size={12} />{permission}</span>
                ))}
              </div>
            </section>
          ))}
        </div>
      )}

      {tab === "audit" && (
        <section className="card">
          <div className="card-head">
            <div>
              <div className="card-title">审计日志</div>
              <div className="card-sub">只记录身份、访问控制和配置动作，不记录容量数值</div>
            </div>
            <span className="small muted-2"><Clock3 size={12} /> 最近 {audit.length} 条</span>
          </div>
          <div className="card-body table-wrap">
            {audit.length === 0 ? (
              <EmptyState icon={<Activity size={26} />} title="还没有审计事件" description="登录、创建账号、修改角色后会在这里留下记录。" compact />
            ) : (
              <table className="table audit-table">
                <thead><tr><th>时间</th><th>动作</th><th>对象</th><th>操作者</th><th>详情</th></tr></thead>
                <tbody>
                  {audit.map((event) => (
                    <tr key={event.id}>
                      <td className="mono small muted">{formatDateTime(event.at)}</td>
                      <td><Badge tone={event.action.includes("failed") ? "red" : event.action.includes("delete") ? "amber" : "neutral"} subtle>{actionLabel[event.action] ?? event.action}</Badge></td>
                      <td className="mono small">{event.target || "—"}</td>
                      <td className="small">{event.actorName || "系统"}</td>
                      <td className="small muted">{event.detail || "—"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </div>
        </section>
      )}

      <UserForm open={formOpen} user={editing} onClose={() => setFormOpen(false)} onSaved={load} />
      <PasswordForm open={Boolean(resetting)} user={resetting} onClose={() => setResetting(null)} onSaved={load} />
      <ConfirmDialog
        open={Boolean(deleting)}
        title="删除账号"
        message={`确认删除「${deleting?.username ?? ""}」？该账号的所有会话会立即失效，操作不可撤销。`}
        confirmLabel="删除账号"
        busy={deleteBusy}
        onConfirm={remove}
        onClose={() => setDeleting(null)}
      />
    </>
  );
}
