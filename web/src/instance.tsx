import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "./api";
import type { BuildInfo, Settings, SourceView } from "./types";

interface InstanceValue {
  settings: Settings | null;
  health: BuildInfo | null;
  connections: SourceView[];
  loading: boolean;
  refresh: () => Promise<void>;
}

const InstanceContext = createContext<InstanceValue>({
  settings: null,
  health: null,
  connections: [],
  loading: true,
  refresh: async () => undefined,
});

export function InstanceProvider({ children }: { children: ReactNode }) {
  const [settings, setSettings] = useState<Settings | null>(null);
  const [health, setHealth] = useState<BuildInfo | null>(null);
  const [connections, setConnections] = useState<SourceView[]>([]);
  const [loading, setLoading] = useState(true);

  const refresh = useCallback(async () => {
    const [healthResult, settingsResult, connectionsResult] = await Promise.allSettled([
      api.health(),
      api.settings(),
      api.connections(),
    ]);
    if (healthResult.status === "fulfilled") setHealth(healthResult.value);
    if (settingsResult.status === "fulfilled") setSettings(settingsResult.value);
    if (connectionsResult.status === "fulfilled") setConnections(connectionsResult.value);
    setLoading(false);
  }, []);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  return (
    <InstanceContext.Provider value={{ settings, health, connections, loading, refresh }}>
      {children}
    </InstanceContext.Provider>
  );
}

export function useInstance() {
  return useContext(InstanceContext);
}
