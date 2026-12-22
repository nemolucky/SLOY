import { Outlet, useMatch } from "react-router";

import { Header } from "@/widgets/header";
import { Footer } from "@/widgets/footer";
import { BottomNavigation } from "@/widgets/bottom-navigation";

export function MainLayout() {
  const orderMatch = useMatch("/orders/:id");
  return (
    <div className="flex min-h-dvh flex-col pb-[calc(var(--bottom-navigation-height)+env(safe-area-inset-bottom)+12px)] tablet:pb-0">
      <Header />
      <main className="wrap min-w-0 flex-1">
        <Outlet />
      </main>
      {!orderMatch && <Footer />}
      <BottomNavigation />
    </div>
  );
}
