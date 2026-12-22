import { Link } from "react-router";

import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";

interface OrderItemsProps {
  showHeading?: boolean;
}

export function OrderItems({ showHeading = true }: OrderItemsProps) {
  return (
    <div className="grid gap-4">
      {showHeading && (
        <h2 className="text-sm font-normal text-muted-foreground">
          Состав заказа
        </h2>
      )}
      {[1, 2].map((productNumber) => (
        <Link
          key={productNumber}
          to={"/catalog/" + productNumber}
          aria-label={"Товар заказа " + productNumber}
          className="flex min-w-0 items-center gap-3"
        >
          <SkeletonLines count={1} />
          <SkeletonBlock className="w-12" />
        </Link>
      ))}
    </div>
  );
}
