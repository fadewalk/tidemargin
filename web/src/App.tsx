import type { ReactNode } from "react";
import { BrowserRouter, Navigate, Route, Routes } from "react-router-dom";
import { Waves } from "lucide-react";
import { useAuth } from "./auth";
import { Layout } from "./components/Layout";
import { InstanceProvider } from "./instance";
import { LoginPage, SetupPage } from "./pages/Login";
import { Overview } from "./pages/Overview";
import { Resources } from "./pages/Resources";
import { ResourceDetail } from "./pages/ResourceDetail";
import { Reviews } from "./pages/Reviews";
import { ReviewDetail } from "./pages/ReviewDetail";
import { Reports } from "./pages/Reports";
import { Tasks } from "./pages/Tasks";
import { Sources } from "./pages/Sources";
import { Settings } from "./pages/Settings";
import { Users } from "./pages/Users";
import type { Permission } from "./types";

function AuthLoading() {
  return (
    <div className="auth-loading">
      <div className="auth-loading-mark"><Waves size={22} /></div>
      <div className="auth-loading-name">TIDEMARGIN</div>
      <div className="auth-loading-bar"><span /></div>
      <div className="auth-loading-note">正在确认实例状态…</div>
    </div>
  );
}

function RequirePermission({ permission, children }: { permission: Permission; children: ReactNode }) {
  const { can } = useAuth();
  if (!can(permission)) return <Navigate to="/" replace />;
  return <>{children}</>;
}

export default function App() {
  const { loading, setupRequired, status } = useAuth();

  if (loading) return <AuthLoading />;
  if (setupRequired) return <SetupPage />;
  if (!status?.authenticated && !status?.authDisabled) return <LoginPage />;

  return (
    <InstanceProvider>
      <BrowserRouter>
        <Routes>
          <Route element={<Layout />}>
            <Route index element={<Overview />} />
            <Route path="resources" element={<Resources />} />
            <Route path="resources/:id" element={<ResourceDetail />} />
            <Route path="reviews" element={<Reviews />} />
            <Route path="reviews/:id" element={<ReviewDetail />} />
            <Route path="sources" element={<Sources />} />
            <Route path="reports" element={<Reports />} />
            <Route path="tasks" element={<Tasks />} />
            <Route path="settings" element={<RequirePermission permission="settings:manage"><Settings /></RequirePermission>} />
            <Route path="users" element={<RequirePermission permission="users:manage"><Users /></RequirePermission>} />
            <Route path="*" element={<Navigate to="/" replace />} />
          </Route>
        </Routes>
      </BrowserRouter>
    </InstanceProvider>
  );
}
