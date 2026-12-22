import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { RouterProvider } from "react-router/dom";

import { ThemeProvider } from "@/app/providers/theme-provider";
import { APP_ROUTER } from "@/app/router";

import "@/app/styles/index.css";

const rootElement = document.getElementById("root");
if (!rootElement) {
  throw new Error("Не найден корневой элемент приложения #root");
}

createRoot(rootElement).render(
  <StrictMode>
    <ThemeProvider>
      <RouterProvider router={APP_ROUTER} />
    </ThemeProvider>
  </StrictMode>,
);
