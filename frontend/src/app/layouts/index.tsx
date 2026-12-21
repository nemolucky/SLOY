import { Link, Outlet } from "react-router";
import { Logo, ShopNav, AdminMenu, AdminNav } from "@/widgets/navigation";
export function MainLayout() {
  return (
    <div className="flex min-h-dvh flex-col pb-[calc(72px+env(safe-area-inset-bottom))] md:pb-0">
      <header className="border-b">
        <div className="wrap flex h-16 items-center justify-between md:h-22">
          <Logo />
          <Link className="text-sm md:hidden" to="/login">
            Войти
          </Link>
          <ShopNav />
        </div>
      </header>
      <main className="wrap flex-1 py-6 md:py-10">
        <Outlet />
      </main>
      <footer className="border-t">
        <div className="wrap flex flex-wrap gap-6 py-7 text-sm">
          <span className="mr-auto text-muted-foreground">
            Все десерты изготавливаются на заказ
          </span>
          <Link to="/login">Войти</Link>
          <Link to="/admin">Панель кондитера</Link>
        </div>
      </footer>
    </div>
  );
}
export function AdminLayout() {
  return (
    <div className="min-h-dvh lg:grid lg:grid-cols-[240px_minmax(0,1fr)]">
      <aside className="hidden border-r p-6 lg:flex lg:flex-col lg:gap-10">
        <Logo />
        <AdminNav />
      </aside>
      <div>
        <header className="flex items-center gap-4 border-b px-5 py-5 lg:px-10">
          <AdminMenu />
          Панель кондитера
          <Link to="/" className="ml-auto text-sm">
            В магазин
          </Link>
        </header>
        <main className="mx-auto max-w-6xl p-5 lg:p-10">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
export function AuthLayout() {
  return (
    <main className="grid min-h-dvh place-content-center justify-items-center gap-9 p-5">
      <Logo />
      <div className="w-[min(400px,88vw)]">
        <Outlet />
      </div>
      <Link to="/catalog">Вернуться в каталог</Link>
    </main>
  );
}
