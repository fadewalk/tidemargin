import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { api } from "./api";
import type { AuthStatus, Permission, User } from "./types";

interface AuthValue {
  status: AuthStatus | null;
  loading: boolean;
  user: User | null;
  permissions: string[];
  ldapEnabled: boolean;
  setupRequired: boolean;
  setupTokenRequired: boolean;
  authDisabled: boolean;
  can: (permission: Permission) => boolean;
  login: (username: string, password: string, remember: boolean) => Promise<void>;
  setup: (username: string, displayName: string, password: string, setupToken: string) => Promise<void>;
  logout: () => Promise<void>;
  refresh: () => Promise<void>;
}

const AuthContext = createContext<AuthValue>({
  status: null,
  loading: true,
  user: null,
  permissions: [],
  ldapEnabled: false,
  setupRequired: false,
  setupTokenRequired: false,
  authDisabled: false,
  can: () => false,
  login: async () => undefined,
  setup: async () => undefined,
  logout: async () => undefined,
  refresh: async () => undefined,
});

export function AuthProvider({ children }: { children: ReactNode }) {
  const [status, setStatus] = useState<AuthStatus | null>(null);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    try {
      const next = await api.authStatus();
      setStatus(next);
    } catch {
      setStatus({ setupRequired: false, authenticated: false, ldapEnabled: false });
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  useEffect(() => {
    const onUnauthorized = () => {
      setStatus((current) => ({
        setupRequired: false,
        authenticated: false,
        ldapEnabled: current?.ldapEnabled ?? false,
      }));
    };
    window.addEventListener("tidemargin:unauthorized", onUnauthorized);
    return () => window.removeEventListener("tidemargin:unauthorized", onUnauthorized);
  }, []);

  const login = useCallback(async (username: string, password: string, remember: boolean) => {
    await api.login(username, password, remember);
    const next = await api.authStatus();
    setStatus(next);
  }, []);

  const setup = useCallback(async (username: string, displayName: string, password: string, setupToken: string) => {
    await api.setup(username, displayName, password, setupToken);
    const next = await api.authStatus();
    setStatus(next);
  }, []);

  const logout = useCallback(async () => {
    try {
      await api.logout();
    } finally {
      setStatus({ setupRequired: false, authenticated: false, ldapEnabled: status?.ldapEnabled ?? false });
    }
  }, [status?.ldapEnabled]);

  const value = useMemo<AuthValue>(() => {
    const permissions = status?.permissions ?? [];
    return {
      status,
      loading,
      user: status?.user ?? null,
      permissions,
      ldapEnabled: status?.ldapEnabled ?? false,
      setupRequired: status?.setupRequired ?? false,
      setupTokenRequired: status?.setupTokenRequired ?? false,
      authDisabled: status?.authDisabled ?? false,
      can: (permission) => permissions.includes(permission),
      login,
      setup,
      logout,
      refresh,
    };
  }, [status, loading, login, setup, logout, refresh]);

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth() {
  return useContext(AuthContext);
}
