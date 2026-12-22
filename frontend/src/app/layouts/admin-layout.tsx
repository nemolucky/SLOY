import { Link, Outlet } from "react-router";

import { AdminMobileMenu } from "@/widgets/admin-mobile-menu";
import { AdminSidebar } from "@/widgets/admin-sidebar";
import { ThemeSwitcher } from "@/shared/ui/theme-switcher";
import { Logo } from "@/shared/ui/logo";

export function AdminLayout() {
  return (
    <div className="min-h-dvh bg-surface tablet:flex">
      <AdminSidebar />
      <div className="min-w-0 flex-1">
        <header className="sticky top-0 z-30 flex items-center justify-between gap-2 border-b bg-background px-4 py-3 tablet:hidden">
          <AdminMobileMenu />
          <div className="flex items-center gap-2 [&_.logo]:text-[22px]">
            <Logo />
            <span className="text-xs text-muted-foreground">Управление</span>
          </div>
          <ThemeSwitcher />
          <Link to="/" className="text-sm text-muted-foreground">
            Магазин
          </Link>
        </header>
        <main className="admin-main min-w-0 p-4 mobile:py-5 tablet:px-8 tablet:py-7">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
