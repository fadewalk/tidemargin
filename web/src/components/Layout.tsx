import { useEffect, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import {
  Boxes,
  Droplets,
  FileText,
  GitPullRequest,
  LayoutDashboard,
  Moon,
  Plug,
  Sun,
} from "lucide-react";
import { api } from "../api";
import { useTheme } from "../theme";

const nav = [
  { to: "/", label: "总览", icon: LayoutDashboard, end: true },
  { to: "/reviews", label: "容量评审", icon: GitPullRequest, badge: true },
  { to: "/resources", label: "资源水位", icon: Boxes },
  { to: "/sources", label: "数据源", icon: Plug },
  { to: "/reports", label: "容量报告", icon: FileText },
];

export function Layout() {
  const location = useLocation();
  const { theme, toggle } = useTheme();
  const [pending, setPending] = useState(0);
  const [sourceCount, setSourceCount] = useState(0);
  const [sourceDegraded, setSourceDegraded] = useState(false);

  useEffect(() => {
    api
      .overview()
      .then((o) => setPending(o.kpis.pendingReviews))
      .catch(() => setPending(0));
    api
      .sources()
      .then((sources) => {
        setSourceCount(sources.length);
        setSourceDegraded(sources.some((s) => s.status !== "ok"));
      })
      .catch(() => setSourceCount(0));
  }, []);

  const crumb = (() => {
    const path = location.pathname;
    if (path.startsWith("/resources/")) return "资源详情";
    if (path === "/resources") return "资源水位";
    if (path.startsWith("/reviews/")) return "评审详情";
    if (path === "/reviews") return "容量评审";
    if (path === "/sources") return "数据源";
    if (path === "/reports") return "容量报告";
    return "总览";
  })();

  return (
    <div className="app">
      <aside className="sidebar">
        <div className="brand">
          <div className="brand-mark">
            <Droplets size={17} strokeWidth={2.4} />
          </div>
          <div>
            <div className="brand-name">WATERLINE</div>
            <div className="brand-sub">Capacity Review</div>
          </div>
        </div>

        <nav className="nav">
          <div className="nav-label">Workspace</div>
          {nav.map((item) => {
            const Icon = item.icon;
            return (
              <NavLink
                key={item.to}
                to={item.to}
                end={item.end}
                className={({ isActive }) => `nav-item ${isActive ? "active" : ""}`}
              >
                <Icon size={15} strokeWidth={2} />
                <span>{item.label}</span>
                {item.badge && pending > 0 && <span className="nav-badge">{pending}</span>}
              </NavLink>
            );
          })}
        </nav>

        <div className="sidebar-foot">
          <div>v0.3 · config-driven</div>
          <div>跨域容量水位与评审</div>
        </div>
      </aside>

      <main className="main">
        <header className="topbar">
          <div className="crumbs">
            <span>示例集团</span>
            <span>/</span>
            <strong>{crumb}</strong>
          </div>
          <div className="topbar-right">
            <span className="scope-chip">
              <span className={`scope-dot ${sourceDegraded ? "warn" : ""}`} />
              {sourceCount} 个数据源
            </span>
            <button
              className="btn btn-ghost theme-toggle"
              onClick={toggle}
              title={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
            >
              {theme === "dark" ? <Sun size={14} /> : <Moon size={14} />}
            </button>
            <span className="avatar">W</span>
          </div>
        </header>
        <div className="content">
          <Outlet />
        </div>
      </main>
    </div>
  );
}
