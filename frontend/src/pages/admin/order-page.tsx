import { useParams } from "react-router";

import { OrderWorkspace } from "@/widgets/order-workspace";

export function AdminOrderPage() {
  const { id: orderId } = useParams();
  return <OrderWorkspace orderId={orderId} view="admin" />;
}
