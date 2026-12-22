import { useState } from "react";

import { ActionLink } from "@/shared/ui/action-link";
import {
  SkeletonBlock,
  FieldPlaceholder,
  FieldPlaceholders,
  SkeletonLines,
} from "@/shared/ui/wireframe";
import { OrderItems } from "@/widgets/order-items";

const FULFILLMENT_BUTTON_CLASS_NAME =
  "min-h-11 rounded-full border px-5 text-sm aria-pressed:bg-primary aria-pressed:text-primary-foreground";

export function CheckoutPage() {
  const [fulfillmentMethod, setFulfillmentMethod] = useState<
    "delivery" | "pickup"
  >("delivery");
  return (
    <div className="page">
      <h1>Оформление заказа</h1>
      <div className="split pt-8">
        <div className="stack gap-6">
          <section className="stack gap-4">
            <h2>Получатель</h2>
            <FieldPlaceholders
              labels={["Имя получателя *", "Телефон получателя *"]}
            />
          </section>
          <section className="stack gap-4">
            <h2>Способ получения</h2>
            <div className="flex gap-2">
              <button
                type="button"
                aria-pressed={fulfillmentMethod === "delivery"}
                onClick={() => setFulfillmentMethod("delivery")}
                className={FULFILLMENT_BUTTON_CLASS_NAME}
              >
                Доставка
              </button>
              <button
                type="button"
                aria-pressed={fulfillmentMethod === "pickup"}
                onClick={() => setFulfillmentMethod("pickup")}
                className={FULFILLMENT_BUTTON_CLASS_NAME}
              >
                Самовывоз
              </button>
            </div>
            {fulfillmentMethod === "delivery" ? (
              <FieldPlaceholder label="Адрес доставки *" />
            ) : (
              <div className="rounded-xl bg-surface p-4">
                <SkeletonLines count={3} />
              </div>
            )}
          </section>
          <FieldPlaceholder
            label="Комментарий к заказу (необязательно)"
            multiline
          />
        </div>
        <aside className="summary">
          <h2>Ваш заказ</h2>
          <OrderItems showHeading={false} />
          <div className="border-t" />
          <div className="flex flex-wrap justify-between gap-3">
            <span className="text-sm text-muted-foreground">
              Предварительный итог
            </span>
            <SkeletonBlock className="h-5 w-20" />
          </div>
          <div className="rounded-r-xl border-l-2 border-border-strong bg-accent p-4">
            <SkeletonLines count={2} />
          </div>
          <ActionLink to="/orders/101" label="Отправить заказ" />
        </aside>
      </div>
    </div>
  );
}
