import {
  SkeletonBlock,
  FieldPlaceholders,
  SkeletonLines,
} from "@/shared/ui/wireframe";
import { OrderItems } from "@/widgets/order-items";
import { cn } from "@/shared/lib/utils";

interface OrderDetailsProps {
  orderId?: string;
  view: "customer" | "admin";
  className?: string;
}

export function OrderDetails({ orderId, view, className }: OrderDetailsProps) {
  return (
    <section
      id="order-order"
      role="tabpanel"
      aria-labelledby="tab-order"
      className={cn(
        "panel gap-5 p-4 mobile:p-6 tablet:flex",
        view === "admin" && "border bg-card",
        className,
      )}
    >
      <div className="grid gap-3">
        <h1 className="section-heading">Заказ №{orderId}</h1>
        <SkeletonLines />
      </div>
      <div className="grid gap-3">
        {["Итоговая стоимость", "Дата готовности", "Получение"].map((label) => (
          <div
            key={label}
            className="flex min-w-0 items-center justify-between gap-3 text-sm"
          >
            <span className="text-muted-foreground">{label}</span>
            <SkeletonBlock className="h-2 w-20" />
          </div>
        ))}
      </div>
      <div className="border-t" />
      <OrderItems />
      <div className="border-t" />
      {view === "admin" ? (
        <>
          <FieldPlaceholders
            labels={[
              "Итоговая стоимость (₽)",
              "Причина изменения стоимости",
              "Согласованная дата и время · МСК",
              "Способ получения",
              "Адрес доставки",
            ]}
          />
          <div aria-hidden="true" className="grid gap-2">
            <SkeletonBlock className="h-10 w-full rounded-button" />
            <SkeletonBlock className="h-12 w-full rounded-button bg-border-strong" />
            <SkeletonBlock className="h-10 w-full rounded-button" />
          </div>
        </>
      ) : (
        <section className="grid gap-4">
          <h2 className="text-sm font-normal text-muted-foreground">
            История статусов
          </h2>
          {[1, 2, 3].map((statusIndex) => (
            <div key={statusIndex} className="flex items-start gap-3">
              <SkeletonBlock className="mt-1 size-2 rounded-full" />
              <SkeletonLines />
            </div>
          ))}
        </section>
      )}
    </section>
  );
}
