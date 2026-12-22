import {
  useEffect,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";

import { ThemeContext, type Theme } from "@/shared/lib/theme/theme-context";

interface ThemeProviderProps {
  children: ReactNode;
}

function getInitialTheme(): Theme {
  const theme = document.documentElement.dataset.theme;
  return theme === "light" || theme === "dark" ? theme : "system";
}

function subscribeToSystemTheme(onChange: () => void) {
  const mediaQuery = window.matchMedia("(prefers-color-scheme: dark)");
  mediaQuery.addEventListener("change", onChange);
  return () => mediaQuery.removeEventListener("change", onChange);
}

function getSystemTheme(): "light" | "dark" {
  return window.matchMedia("(prefers-color-scheme: dark)").matches
    ? "dark"
    : "light";
}

export function ThemeProvider({ children }: ThemeProviderProps) {
  const [theme, setTheme] = useState<Theme>(getInitialTheme);
  const systemTheme = useSyncExternalStore(
    subscribeToSystemTheme,
    getSystemTheme,
  );
  const resolvedTheme = theme === "system" ? systemTheme : theme;

  useEffect(() => {
    document.documentElement.classList.toggle("dark", resolvedTheme === "dark");
    document.documentElement.dataset.theme = theme;
  }, [theme, resolvedTheme]);

  function changeTheme(nextTheme: Theme) {
    setTheme(nextTheme);

    try {
      localStorage.setItem("sloy-theme", nextTheme);
    } catch {
      // Без localStorage выбор действует до перезагрузки страницы.
    }
  }

  return (
    <ThemeContext.Provider
      value={{ theme, resolvedTheme, setTheme: changeTheme }}
    >
      {children}
    </ThemeContext.Provider>
  );
}
