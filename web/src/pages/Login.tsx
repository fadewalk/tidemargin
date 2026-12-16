import { useState, type FormEvent } from "react";
import { Eye, EyeOff, KeyRound, LockKeyhole, ShieldCheck, UserRound } from "lucide-react";
import { useAuth } from "../auth";
import { BrandMark } from "../components/BrandMark";
import { Spinner } from "../components/ui";

function PasswordInput({
  value,
  onChange,
  placeholder,
  autoComplete,
  autoFocus,
}: {
  value: string;
  onChange: (value: string) => void;
  placeholder: string;
  autoComplete: string;
  autoFocus?: boolean;
}) {
  const [visible, setVisible] = useState(false);
  return (
    <div className="auth-input">
      <LockKeyhole size={16} />
      <input
        type={visible ? "text" : "password"}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        placeholder={placeholder}
        autoComplete={autoComplete}
        autoFocus={autoFocus}
      />
      <button type="button" className="auth-eye" onClick={() => setVisible((current) => !current)} aria-label={visible ? "隐藏密码" : "显示密码"}>
        {visible ? <EyeOff size={15} /> : <Eye size={15} />}
      </button>
    </div>
  );
}

function AuthVisual({ setup }: { setup?: boolean }) {
  return (
    <section className="auth-visual" aria-hidden="true">
      <div className="auth-grid" />
      <div className="auth-visual-top">
        <span className="auth-mark"><BrandMark size={22} /></span>
        <span className="auth-wordmark">TIDEMARGIN</span>
        <span className="auth-wordmark-sub">capacity review</span>
      </div>
      <div className="auth-visual-copy">
        <div className="auth-kicker">{setup ? "FIRST RUN" : "CAPACITY, WITH EVIDENCE"}</div>
        <h1>把容量判断<br />从截图和表格里<br /><em>拿出来。</em></h1>
        <p>
          跨域统一水位、余量天数和证据链。不是一个更漂亮的监控大盘，
          而是一条可以被复核、被审批、被执行的容量决策路径。
        </p>
      </div>
      <div className="auth-proof">
        <div><b>01</b><span>统一水位</span><i>water level</i></div>
        <div><b>02</b><span>余量优先</span><i>headroom first</i></div>
        <div><b>03</b><span>评审闭环</span><i>review loop</i></div>
      </div>
      <div className="auth-visual-foot">
        <span className="status-dot ok" /> Self-hosted · SQLite · Prometheus native
      </div>
    </section>
  );
}

function AuthShell({ children, setup }: { children: React.ReactNode; setup?: boolean }) {
  return (
    <div className="auth-page">
      <AuthVisual setup={setup} />
      <section className="auth-panel">
        <div className="auth-panel-inner">
          <div className="auth-mobile-brand">
            <span className="auth-mark"><BrandMark size={20} /></span>
            <span>TIDEMARGIN</span>
          </div>
          {children}
          <div className="auth-foot">
            <span>TideMargin v0.16.0</span>
            <span>容量评审 · 不是容量大盘</span>
          </div>
        </div>
      </section>
    </div>
  );
}

export function LoginPage() {
  const { login, ldapEnabled } = useAuth();
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [remember, setRemember] = useState(true);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError("");
    if (!username.trim() || !password) {
      setError("请输入用户名和密码");
      return;
    }
    setBusy(true);
    try {
      await login(username.trim(), password, remember);
    } catch (err) {
      setError(err instanceof Error ? err.message : "登录失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell>
      <div className="auth-card">
        <div className="auth-card-head">
          <div className="eyebrow">Welcome back</div>
          <h2>登录 TideMargin</h2>
          <p>使用本地账号，或由目录服务验证的 LDAP 账号。</p>
        </div>

        {ldapEnabled && (
          <div className="auth-hint">
            <ShieldCheck size={14} />
            <span>LDAP 已启用。目录账号首次登录会自动创建为只读成员，管理员可再调整角色。</span>
          </div>
        )}

        <form onSubmit={submit} className="auth-form">
          <label className="auth-field">
            <span>用户名</span>
            <div className="auth-input">
              <UserRound size={16} />
              <input
                value={username}
                onChange={(event) => setUsername(event.target.value)}
                placeholder="your.name"
                autoComplete="username"
                autoFocus
              />
            </div>
          </label>
          <label className="auth-field">
            <span>密码</span>
            <PasswordInput value={password} onChange={setPassword} placeholder="输入密码" autoComplete="current-password" />
          </label>

          <div className="auth-row">
            <label className="auth-check">
              <input type="checkbox" checked={remember} onChange={(event) => setRemember(event.target.checked)} />
              <span>保持登录 7 天</span>
            </label>
            <span className="auth-secure"><KeyRound size={12} /> 会话 Cookie</span>
          </div>

          {error && <div className="auth-error">{error}</div>}

          <button className="btn btn-primary auth-submit" type="submit" disabled={busy}>
            {busy ? <Spinner label="验证中" /> : <><LockKeyhole size={15} /> 登录</>}
          </button>
        </form>

        <div className="auth-note">
          没有账号？TideMargin 不开放自助注册。请联系实例管理员在「访问控制」中创建账号。
        </div>
      </div>
    </AuthShell>
  );
}

export function SetupPage() {
  const { setup, setupTokenRequired } = useAuth();
  const [setupToken, setSetupToken] = useState("");
  const [username, setUsername] = useState("admin");
  const [displayName, setDisplayName] = useState("");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setError("");
    if (setupTokenRequired && !setupToken.trim()) {
      setError("请输入初始化令牌（见服务启动日志或 TIDEMARGIN_SETUP_TOKEN）");
      return;
    }
    if (!username.trim()) {
      setError("请输入管理员用户名");
      return;
    }
    if (password.length < 10) {
      setError("密码至少 10 位");
      return;
    }
    if (password !== confirm) {
      setError("两次输入的密码不一致");
      return;
    }
    setBusy(true);
    try {
      await setup(username.trim(), displayName.trim(), password, setupToken.trim());
    } catch (err) {
      setError(err instanceof Error ? err.message : "初始化失败");
    } finally {
      setBusy(false);
    }
  };

  return (
    <AuthShell setup>
      <div className="auth-card">
        <div className="auth-card-head">
          <div className="eyebrow">First run · 仅此一次</div>
          <h2>创建第一个管理员</h2>
          <p>这个实例还没有账号。第一个账号拥有全部权限，请使用本地密码，不依赖外部目录。</p>
        </div>

        <div className="auth-steps">
          <span className="active">1 创建管理员</span>
          <i />
          <span>2 接入数据源</span>
          <i />
          <span>3 开始评审</span>
        </div>

        <form onSubmit={submit} className="auth-form">
          {setupTokenRequired && (
            <label className="auth-field">
              <span>初始化令牌 <i className="auth-req">仅首次启动需要</i></span>
              <div className="auth-input">
                <KeyRound size={16} />
                <input
                  value={setupToken}
                  onChange={(event) => setSetupToken(event.target.value)}
                  placeholder="启动日志中的 setup token"
                  autoComplete="off"
                />
              </div>
            </label>
          )}
          <div className="auth-two">
            <label className="auth-field">
              <span>用户名</span>
              <div className="auth-input">
                <UserRound size={16} />
                <input value={username} onChange={(event) => setUsername(event.target.value)} placeholder="admin" autoComplete="username" autoFocus />
              </div>
            </label>
            <label className="auth-field">
              <span>显示名称</span>
              <div className="auth-input">
                <ShieldCheck size={16} />
                <input value={displayName} onChange={(event) => setDisplayName(event.target.value)} placeholder="平台负责人" autoComplete="name" />
              </div>
            </label>
          </div>
          <label className="auth-field">
            <span>密码 <i className="auth-req">至少 10 位</i></span>
            <PasswordInput value={password} onChange={setPassword} placeholder="设置管理员密码" autoComplete="new-password" />
          </label>
          <label className="auth-field">
            <span>确认密码</span>
            <PasswordInput value={confirm} onChange={setConfirm} placeholder="再次输入密码" autoComplete="new-password" />
          </label>

          {error && <div className="auth-error">{error}</div>}

          <button className="btn btn-primary auth-submit" type="submit" disabled={busy}>
            {busy ? <Spinner label="初始化中" /> : <><ShieldCheck size={15} /> 创建并进入</>}
          </button>
        </form>

        <div className="auth-note">
          初始化令牌打印在服务启动日志里，也可以用 <code>TIDEMARGIN_SETUP_TOKEN</code> 预先指定。初始化完成后，这个入口会自动关闭。
        </div>
      </div>
    </AuthShell>
  );
}
