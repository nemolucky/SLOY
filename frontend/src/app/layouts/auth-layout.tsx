import { Outlet } from "react-router";

import { Header } from "@/widgets/header";

export function AuthLayout() {
  return (
    <>
      <Header />
      <main className="flex min-h-[calc(100dvh-var(--header-height))] flex-col items-center justify-center gap-6 px-5 py-8">
        <div className="w-full max-w-105">
          <Outlet />
        </div>
      </main>
    </>
  );
}
