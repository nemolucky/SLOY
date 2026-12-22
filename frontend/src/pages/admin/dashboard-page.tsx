import { Link } from "react-router";

import { SkeletonBlock } from "@/shared/ui/wireframe";
import { OrderList } from "@/widgets/order-list";

export function AdminDashboardPage() {
  return (
    <div className="stack gap-8">
      <h1>Обзор</h1>
      <div className="grid gap-4 mobile:grid-cols-3">
        {["Новые заказы", "В работе", "К выдаче"].map((label) => (
          <Link to="/admin/orders" key={label} className="admin-panel">
            <h2 className="text-sm text-muted-foreground">{label}</h2>
            <SkeletonBlock className="h-8 w-14" />
          </Link>
        ))}
      </div>
      <section className="admin-panel">
        <h2>Заказы за месяц</h2>
        <div
          aria-label="Место для графика"
          className="h-56 rounded-xl border bg-surface"
        />
      </section>
      <section className="stack">
        <div className="page-heading">
          <h2 className="section-heading">Последние заказы</h2>
          <Link to="/admin/orders" className="text-sm">
            Все заказы →
          </Link>
        </div>
        <OrderList view="admin" count={3} />
      </section>
    </div>
  );
}
