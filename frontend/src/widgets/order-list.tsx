import { Link } from "react-router";

import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";

interface OrderListProps {
  view?: "customer" | "admin";
  count?: number;
}

interface AdminOrderTableProps {
  orderIds: number[];
}

interface OrderCardProps {
  orderId: number;
  view: "customer" | "admin";
}

export function OrderList({ view = "customer", count = 5 }: OrderListProps) {
  const orderIds = Array.from({ length: count }, (_, index) => index + 101);
  const isAdmin = view === "admin";

  return (
    <>
      {isAdmin && <AdminOrderTable orderIds={orderIds} />}
      <div className={isAdmin ? "grid gap-2 table:hidden" : "grid gap-4"}>
        {orderIds.map((orderId) => (
          <OrderCard key={orderId} orderId={orderId} view={view} />
        ))}
      </div>
    </>
  );
}

function AdminOrderTable({ orderIds }: AdminOrderTableProps) {
  return (
    <div className="table-card hidden table:block">
      <table className="data-table" aria-label="Заказы">
        <thead>
          <tr>
            {[
              "Номер",
              "Клиент",
              "Тип",
              "Статус",
              "Стоимость",
              "Готовность",
              "Чат",
            ].map((label) => (
              <th key={label} scope="col">
                {label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {orderIds.map((orderId) => (
            <tr key={orderId}>
              <td>
                <Link
                  aria-label={`Открыть заказ ${orderId}`}
                  to={`/admin/orders/${orderId}`}
                  className="block py-2"
                >
                  <SkeletonBlock className="w-3/4" />
                </Link>
              </td>
              {Array.from({ length: 5 }, (_, columnIndex) => (
                <td key={columnIndex}>
                  <SkeletonBlock
                    className={
                      columnIndex === 2
                        ? "h-6 w-full rounded-full"
                        : "h-2 w-3/4"
                    }
                  />
                </td>
              ))}
              <td>
                <Link
                  to={`/admin/orders/${orderId}`}
                  aria-label={`Открыть переписку по заказу ${orderId}`}
                  className="text-xs underline underline-offset-4"
                >
                  Открыть →
                </Link>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function OrderCard({ orderId, view }: OrderCardProps) {
  const orderPath = view === "admin" ? "/admin/orders" : "/orders";

  return (
    <Link
      aria-label={`Открыть заказ ${orderId}`}
      to={`${orderPath}/${orderId}`}
      className="grid gap-3.5 rounded-[18px] border bg-card p-5 hover:border-border-strong"
    >
      <div className="flex min-w-0 items-center justify-between gap-4">
        <SkeletonLines count={1} className="max-w-64" />
        <SkeletonBlock className="h-6 w-24 rounded-full" />
      </div>
      <div className="flex min-w-0 items-center justify-between gap-4">
        {view === "admin" ? (
          <SkeletonLines />
        ) : (
          <div className="flex gap-2">
            {[1, 2].map((itemNumber) => (
              <SkeletonBlock
                key={itemNumber}
                className="size-12 rounded-[10px]"
              />
            ))}
          </div>
        )}
        <SkeletonLines className="max-w-40 justify-items-end" />
      </div>
    </Link>
  );
}
