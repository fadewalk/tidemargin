import { useEffect, useState } from "react";
import { AlertTriangle, KeyRound, ShieldCheck } from "lucide-react";
import { api } from "../api";
import type { Role, User } from "../types";
import { Badge, Drawer, Field, Spinner, Switch, useToast } from "./ui";

const roleOptions: Array<{ value: Role; label: string; hint: string }> = [
  { value: "admin", label: "管理员", hint: "全部权限，包括用户、设置与审计" },
  { value: "editor", label: "编辑者", hint: "维护数据源和资源目录，发起评审" },
  { value: "viewer", label: "只读", hint: "查看水位、证据与报告" },
];

export function UserForm({
  open,
  user,
  onClose,
  onSaved,
}: {
  open: boolean;
  user: User | null;
  onClose: () => void;
  onSaved: () => Promise<void> | void;
}) {
  const toast = useToast();
  const editing = Boolean(user);
  const [username, setUsername] = useState("");
  const [displayName, setDisplayName] = useState("");
  const [email, setEmail] = useState("");
  const [role, setRole] = useState<Role>("viewer");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!open) return;
    setUsername(user?.username ?? "");
    setDisplayName(user?.displayName ?? "");
    setEmail(user?.email ?? "");
    setRole(user?.role ?? "viewer");
    setPassword("");
    setConfirm("");
    setEnabled(user?.enabled ?? true);
    setError("");
  }, [open, user]);

  const submit = async () => {
    setError("");
    if (!editing) {
      if (!username.trim()) return setError("请输入用户名");
      if (password.length < 10) return setError("初始密码至少 10 位");
      if (password !== confirm) return setError("两次输入的密码不一致");
    }
    setBusy(true);
    try {
      if (editing && user) {
        await api.updateUser(user.id, { displayName: displayName.trim(), email: email.trim(), role, enabled });
        toast(`已更新「${user.username}」`, "success");
      } else {
        await api.createUser({
          username: username.trim(), displayName: displayName.trim(), email: email.trim(), password, role,
        });
        toast(`已创建账号「${username.trim()}」`, "success");
      }
      await onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title={editing ? "编辑账号" : "新建账号"}
      subtitle={editing ? `${user?.username} · ${user?.source === "ldap" ? "LDAP 目录账号" : "本地账号"}` : "账号创建后，用户可以用自己的密码登录"}
      footer={
        <>
          <button className="btn btn-ghost" onClick={onClose} disabled={busy}>取消</button>
          <button className="btn btn-primary" onClick={submit} disabled={busy}>
            {busy ? <Spinner label="保存中" /> : editing ? "保存修改" : "创建账号"}
          </button>
        </>
      }
    >
      <div className="form-stack">
        {error && <div className="auth-error form-error"><AlertTriangle size={14} />{error}</div>}

        {!editing && (
          <Field label="用户名" required hint="3-32 位字母、数字、点、下划线或连字符；登录后不可修改">
            <input className="form-input" value={username} onChange={(event) => setUsername(event.target.value)} placeholder="zhang.san" autoComplete="off" />
          </Field>
        )}
        <div className="form-grid">
          <Field label="显示名称" hint="在导航和审计记录中展示">
            <input className="form-input" value={displayName} onChange={(event) => setDisplayName(event.target.value)} placeholder="张三" />
          </Field>
          <Field label="邮箱" hint="可选，仅用于识别">
            <input className="form-input" type="email" value={email} onChange={(event) => setEmail(event.target.value)} placeholder="name@example.com" />
          </Field>
        </div>

        <Field label="角色" required hint="角色决定能看到什么、能改什么">
          <div className="role-picker">
            {roleOptions.map((option) => (
              <button
                key={option.value}
                type="button"
                className={`role-option ${role === option.value ? "active" : ""}`}
                onClick={() => setRole(option.value)}
              >
                <span className="role-option-head">
                  <b>{option.label}</b>
                  {role === option.value && <ShieldCheck size={13} />}
                </span>
                <i>{option.hint}</i>
              </button>
            ))}
          </div>
        </Field>

        {editing ? (
          <>
            <div className="form-note">
              <KeyRound size={14} />
              <span>{user?.source === "ldap" ? "该账号的密码由 LDAP 目录管理，TideMargin 只保存角色和启用状态。" : "如需重置本地密码，请使用列表中的钥匙操作；重置后所有会话会失效。"}</span>
            </div>
            <Switch checked={enabled} onChange={setEnabled} label="允许登录" hint="停用后立即撤销该账号的所有会话" />
          </>
        ) : (
          <div className="form-grid">
            <Field label="初始密码" required hint="至少 10 位；建议使用密码管理器生成">
              <input className="form-input" type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete="new-password" />
            </Field>
            <Field label="确认密码" required>
              <input className="form-input" type="password" value={confirm} onChange={(event) => setConfirm(event.target.value)} autoComplete="new-password" />
            </Field>
          </div>
        )}

        {editing && user?.source === "ldap" && <Badge tone="accent" subtle>目录账号</Badge>}
      </div>
    </Drawer>
  );
}

export function PasswordForm({
  open,
  user,
  onClose,
  onSaved,
}: {
  open: boolean;
  user: User | null;
  onClose: () => void;
  onSaved: () => Promise<void> | void;
}) {
  const toast = useToast();
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (open) {
      setPassword("");
      setConfirm("");
      setError("");
    }
  }, [open]);

  const submit = async () => {
    if (!user) return;
    if (password.length < 10) return setError("密码至少 10 位");
    if (password !== confirm) return setError("两次输入的密码不一致");
    setBusy(true);
    try {
      await api.resetUserPassword(user.id, password);
      toast(`已重置「${user.username}」的密码`, "success");
      await onSaved();
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Drawer
      open={open}
      onClose={onClose}
      title="重置密码"
      subtitle={user ? `${user.username} · 重置后该账号的所有会话立即失效` : undefined}
      footer={
        <>
          <button className="btn btn-ghost" onClick={onClose} disabled={busy}>取消</button>
          <button className="btn btn-primary" onClick={submit} disabled={busy}>
            {busy ? <Spinner label="重置中" /> : "确认重置"}
          </button>
        </>
      }
    >
      <div className="form-stack">
        {error && <div className="auth-error form-error"><AlertTriangle size={14} />{error}</div>}
        <Field label="新密码" required hint="至少 10 位">
          <input className="form-input" type="password" value={password} onChange={(event) => setPassword(event.target.value)} autoComplete="new-password" autoFocus />
        </Field>
        <Field label="确认新密码" required>
          <input className="form-input" type="password" value={confirm} onChange={(event) => setConfirm(event.target.value)} autoComplete="new-password" />
        </Field>
      </div>
    </Drawer>
  );
}
