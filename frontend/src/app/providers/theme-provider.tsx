import { useEffect, useState, type ReactNode } from "react";

import { ThemeContext, type Theme } from "@/shared/lib/theme/theme-context";

interface ThemeProviderProps {
  children: ReactNode;
}

function getInitialTheme(): Theme {
  const theme = document.documentElement.dataset.theme;
  return theme === "light" || theme === "dark" ? theme : "system";
}

export function ThemeProvider({ children }: ThemeProviderProps) {
  const [theme, setTheme] = useState<Theme>(getInitialTheme);

  useEffect(() => {
    const mediaQuery = window.matchMedia("(prefers-color-scheme: dark)");

    function applyTheme() {
      const isDark =
        theme === "dark" || (theme === "system" && mediaQuery.matches);
      document.documentElement.classList.toggle("dark", isDark);
      document.documentElement.dataset.theme = theme;
    }

    applyTheme();

    if (theme !== "system") return;

    mediaQuery.addEventListener("change", applyTheme);
    return () => mediaQuery.removeEventListener("change", applyTheme);
  }, [theme]);

  function changeTheme(nextTheme: Theme) {
    setTheme(nextTheme);

    try {
      localStorage.setItem("sloy-theme", nextTheme);
    } catch {
      // Без localStorage выбор действует до перезагрузки страницы.
    }
  }

  return (
    <ThemeContext.Provider value={{ theme, setTheme: changeTheme }}>
      {children}
    </ThemeContext.Provider>
  );
}
