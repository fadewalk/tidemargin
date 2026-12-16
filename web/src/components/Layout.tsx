import { useEffect, useRef, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import {
  Boxes,
  Cable,
  ChevronDown,
  ChevronRight,
  FileText,
  GitPullRequest,
  LayoutDashboard,
  ListChecks,
  LogOut,
  Menu,
  Moon,
  Settings2,
  ShieldCheck,
  Sun,
  UserRound,
  UsersRound,
  X,
} from "lucide-react";
import { api } from "../api";
import { BrandMark } from "./BrandMark";
import { useAuth } from "../auth";
import { useInstance } from "../instance";
import { useTheme } from "../theme";
import type { Permission, Role, User } from "../types";

interface NavItem {
  to: string;
  label: string;
  icon: typeof LayoutDashboard;
  end?: boolean;
  badge?: boolean;
  permission?: Permission;
}

const navGroups: Array<{ label: string; items: NavItem[] }> = [
  {
    label: "工作台",
    items: [
      { to: "/", label: "总览", icon: LayoutDashboard, end: true },
      { to: "/reviews", label: "容量评审", icon: GitPullRequest, badge: true },
      { to: "/resources", label: "资源水位", icon: Boxes },
    ],
  },
  {
    label: "配置",
    items: [
      { to: "/sources", label: "数据源接入", icon: Cable },
      { to: "/tasks", label: "任务中心", icon: ListChecks },
      { to: "/settings", label: "实例设置", icon: Settings2, permission: "settings:manage" },
    ],
  },
  {
    label: "访问控制",
    items: [{ to: "/users", label: "用户与权限", icon: ShieldCheck, permission: "users:manage" }],
  },
  {
    label: "输出",
    items: [{ to: "/reports", label: "容量报告", icon: FileText }],
  },
];

const roleLabel: Record<Role, string> = { admin: "管理员", editor: "编辑者", viewer: "只读" };

function initials(user: User | null) {
  if (!user) return "W";
  const value = (user.displayName || user.username).trim();
  if (!value) return "?";
  if (/[\u3400-\u9fff]/.test(value)) return value.slice(0, 1);
  const parts = value.split(/\s+/);
  if (parts.length > 1) return `${parts[0][0]}${parts[1][0]}`.toUpperCase();
  return value.slice(0, 2).toUpperCase();
}

export function Layout() {
  const location = useLocation();
  const { theme, toggle } = useTheme();
  const { user, can, logout } = useAuth();
  const { settings, health, connections } = useInstance();
  const [pending, setPending] = useState(0);
  const [menuOpen, setMenuOpen] = useState(false);
  const [accountOpen, setAccountOpen] = useState(false);
  const accountRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    api
      .overview()
      .then((overview) => setPending(overview.kpis.pendingReviews))
      .catch(() => setPending(0));
  }, [location.pathname]);

  useEffect(() => {
    setMenuOpen(false);
    setAccountOpen(false);
  }, [location.pathname]);

  useEffect(() => {
    if (!accountOpen) return;
    const onDown = (event: MouseEvent) => {
      if (accountRef.current && !accountRef.current.contains(event.target as Node)) setAccountOpen(false);
    };
    const onKey = (event: KeyboardEvent) => event.key === "Escape" && setAccountOpen(false);
    document.addEventListener("mousedown", onDown);
    document.addEventListener("keydown", onKey);
    return () => {
      document.removeEventListener("mousedown", onDown);
      document.removeEventListener("keydown", onKey);
    };
  }, [accountOpen]);

  const visibleGroups = navGroups
    .map((group) => ({ ...group, items: group.items.filter((item) => !item.permission || can(item.permission)) }))
    .filter((group) => group.items.length > 0);

  const managedSources = connections.filter((source) => source.managed);
  const sourceDegraded = health?.status === "degraded" || connections.some((source) => source.status === "error");
  const crumb = (() => {
    const path = location.pathname;
    if (path.startsWith("/resources/")) return "资源详情";
    if (path === "/resources") return "资源水位";
    if (path.startsWith("/reviews/")) return "评审详情";
    if (path === "/reviews") return "容量评审";
    if (path === "/sources") return "数据源接入";
    if (path === "/tasks") return "任务中心";
    if (path === "/settings") return "实例设置";
    if (path === "/users") return "用户与权限";
    if (path === "/reports") return "容量报告";
    return "总览";
  })();

  return (
    <div className="app">
      <aside className={`sidebar ${menuOpen ? "open" : ""}`}>
        <div className="brand">
          <div className="brand-mark">
            <BrandMark size={21} />
          </div>
          <div className="brand-copy">
            <div className="brand-name">TIDEMARGIN</div>
            <div className="brand-sub">capacity review</div>
          </div>
          <button className="icon-btn sidebar-close" onClick={() => setMenuOpen(false)} aria-label="关闭导航">
            <X size={15} />
          </button>
        </div>

        <nav className="nav">
          {visibleGroups.map((group) => (
            <div className="nav-group" key={group.label}>
              <div className="nav-label">{group.label}</div>
              {group.items.map((item) => {
                const Icon = item.icon;
                return (
                  <NavLink
                    key={item.to}
                    to={item.to}
                    end={item.end}
                    className={({ isActive }) => `nav-item ${isActive ? "active" : ""}`}
                  >
                    <Icon size={16} strokeWidth={1.9} />
                    <span>{item.label}</span>
                    {item.badge && pending > 0 && <span className="nav-badge">{pending}</span>}
                  </NavLink>
                );
              })}
            </div>
          ))}
        </nav>

        <div className="sidebar-foot">
          <div className="sidebar-status">
            <span className={`status-dot ${sourceDegraded ? "warn" : "ok"}`} />
            <span>{health?.managed ? "SQLite 已连接" : "演示模式"}</span>
          </div>
          <div className="sidebar-meta">
            <span>{managedSources.length} 个数据源</span>
            <span>v{health?.version ?? "0.15.0"}</span>
          </div>
          <div className="sidebar-note">容量评审，不是容量大盘。</div>
        </div>
      </aside>

      {menuOpen && <div className="sidebar-scrim" onClick={() => setMenuOpen(false)} />}

      <main className="main">
        <header className="topbar">
          <div className="crumbs">
            <button className="icon-btn mobile-menu" onClick={() => setMenuOpen(true)} aria-label="打开导航">
              <Menu size={16} />
            </button>
            <span className="crumb-org">{settings?.orgName ?? "示例集团"}</span>
            <ChevronRight size={12} className="crumb-sep" />
            <strong>{crumb}</strong>
          </div>
          <div className="topbar-right">
            <NavLink className="scope-chip" to="/sources" title="查看数据源接入">
              <span className={`scope-dot ${sourceDegraded ? "warn" : ""}`} />
              {managedSources.length} 个数据源
              {sourceDegraded && <span className="scope-warn">需关注</span>}
            </NavLink>
            <NavLink className="btn btn-ghost topbar-action" to="/resources">
              {can("resources:manage") ? "管理资源" : "资源目录"}
            </NavLink>
            <button
              className="btn btn-ghost theme-toggle"
              onClick={toggle}
              title={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
            >
              {theme === "dark" ? <Sun size={15} /> : <Moon size={15} />}
            </button>

            <div className="topbar-account" ref={accountRef}>
              <button className="account-trigger" onClick={() => setAccountOpen((current) => !current)} aria-expanded={accountOpen}>
                <span className={`avatar role-${user?.role ?? "viewer"}`}>{initials(user)}</span>
                <span className="account-copy">
                  <b>{user?.displayName || user?.username || "演示模式"}</b>
                  <i>{user ? roleLabel[user.role] : "本地演示"}</i>
                </span>
                <ChevronDown size={13} className={accountOpen ? "rotate" : ""} />
              </button>
              {accountOpen && (
                <div className="account-menu">
                  <div className="account-menu-head">
                    <span className={`avatar lg role-${user?.role ?? "viewer"}`}>{initials(user)}</span>
                    <div>
                      <b>{user?.displayName || user?.username || "演示模式"}</b>
                      <span>@{user?.username ?? "demo"} · {user?.source === "ldap" ? "LDAP" : "本地账号"}</span>
                    </div>
                  </div>
                  <div className="account-menu-meta">
                    <span>角色</span>
                    <b>{user ? roleLabel[user.role] : "—"}</b>
                  </div>
                  {user?.lastLoginAt && (
                    <div className="account-menu-meta">
                      <span>上次登录</span>
                      <b>{new Date(user.lastLoginAt).toLocaleString("zh-CN", { month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit" })}</b>
                    </div>
                  )}
                  {can("users:manage") && (
                    <NavLink to="/users" className="account-menu-link"><UsersRound size={14} /> 用户与权限</NavLink>
                  )}
                  {can("settings:manage") && (
                    <NavLink to="/settings" className="account-menu-link"><Settings2 size={14} /> 实例设置</NavLink>
                  )}
                  <div className="account-menu-sep" />
                  {user ? (
                    <button className="account-menu-link danger" onClick={() => void logout()}>
                      <LogOut size={14} /> 退出登录
                    </button>
                  ) : (
                    <NavLink to="/" className="account-menu-link"><UserRound size={14} /> 本地演示</NavLink>
                  )}
                </div>
              )}
            </div>
          </div>
        </header>
        <div className="content">
          <Outlet />
        </div>
      </main>
    </div>
  );
}
