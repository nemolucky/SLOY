import { FilterBarPlaceholder } from "@/shared/ui/wireframe";
import { OrderList } from "@/widgets/order-list";

export function AdminOrdersPage() {
  return (
    <div className="stack gap-6">
      <h1>Заказы</h1>
      <FilterBarPlaceholder />
      <OrderList view="admin" />
    </div>
  );
}
