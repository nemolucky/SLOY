import { ThemeSwitcher } from "@/shared/ui/theme-switcher";
import { Logo } from "@/shared/ui/logo";
import { AdminNavigation, AdminAccount } from "@/widgets/admin-navigation";

export function AdminSidebar() {
  return (
    <aside className="sticky top-0 hidden h-dvh w-(--sidebar-width) shrink-0 flex-col gap-7 overflow-y-auto border-r bg-background px-4 py-6 tablet:flex">
      <header>
        <div className="flex h-7 items-center justify-between">
          <Logo />
          <ThemeSwitcher />
        </div>
        <div className="mt-1 text-sm text-muted-foreground">Управление</div>
      </header>
      <AdminNavigation />
      <AdminAccount />
    </aside>
  );
}
