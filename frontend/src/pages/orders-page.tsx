import { FilterChipsPlaceholder } from "@/shared/ui/wireframe";
import { OrderList } from "@/widgets/order-list";

export function OrdersPage() {
  return (
    <div className="narrow page pt-9">
      <h1 className="mb-5">Мои заказы</h1>
      <div className="mb-6">
        <FilterChipsPlaceholder />
      </div>
      <OrderList />
    </div>
  );
}
