import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "./api";

export type Theme = "dark" | "light";

interface ThemeContextValue {
  theme: Theme;
  toggle: () => void;
}

const ThemeContext = createContext<ThemeContextValue>({
  theme: "light",
  toggle: () => undefined,
});

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [theme, setTheme] = useState<Theme>(() => {
    const fromURL = new URLSearchParams(window.location.search).get("theme");
    if (fromURL === "light" || fromURL === "dark") return fromURL;
    const saved = localStorage.getItem("tidemargin.theme.v2");
    return saved === "dark" ? "dark" : "light";
  });

  useEffect(() => {
    const fromURL = new URLSearchParams(window.location.search).get("theme");
    if (fromURL === "light" || fromURL === "dark") return;
    if (localStorage.getItem("tidemargin.theme.v2")) return;
    let cancelled = false;
    api
      .settings()
      .then((settings) => {
        if (!cancelled && (settings.defaultTheme === "light" || settings.defaultTheme === "dark")) {
          setTheme(settings.defaultTheme);
        }
      })
      .catch(() => undefined);
    return () => {
      cancelled = true;
    };
  }, []);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    localStorage.setItem("tidemargin.theme.v2", theme);
  }, [theme]);

  return (
    <ThemeContext.Provider
      value={{ theme, toggle: () => setTheme((t) => (t === "dark" ? "light" : "dark")) }}
    >
      {children}
    </ThemeContext.Provider>
  );
}

export function useTheme() {
  return useContext(ThemeContext);
}
