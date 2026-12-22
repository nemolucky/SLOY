import { CartItems } from "@/widgets/cart-items";
import { ActionLink } from "@/shared/ui/action-link";
import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";

export function CartPage() {
  return (
    <div className="page">
      <h1>Корзина</h1>
      <div className="split pt-8">
        <div>
          <CartItems />
          <ActionLink
            to="/catalog"
            label="← Продолжить покупки"
            variant="outline"
            className="mt-5"
          />
        </div>
        <aside className="summary">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-base font-normal text-muted-foreground">
              Предварительный итог
            </h2>
            <SkeletonBlock className="h-6 w-24" />
          </div>
          <SkeletonLines count={3} />
          <ActionLink to="/checkout" label="Оформить заказ" />
        </aside>
      </div>
    </div>
  );
}
