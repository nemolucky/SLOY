import { Link } from "react-router";

import {
  SkeletonBlock,
  SkeletonLines,
  QuantityPlaceholder,
} from "@/shared/ui/wireframe";

export function CartItems() {
  return (
    <div>
      {[1, 2].map((productNumber) => (
        <div
          key={productNumber}
          className="grid grid-cols-[68px_minmax(0,1fr)] items-center gap-4 border-b py-4.5 mobile:grid-cols-[88px_minmax(0,1fr)_auto]"
        >
          <Link
            to={"/catalog/" + productNumber}
            aria-label={"Открыть товар " + productNumber}
          >
            <SkeletonBlock className="size-17 rounded-[14px] mobile:size-22" />
          </Link>
          <div className="grid min-w-0 gap-3">
            <div aria-hidden="true" className="flex items-center gap-2">
              <SkeletonBlock className="size-4 border bg-surface" />
              <SkeletonBlock className="h-2 w-14" />
            </div>
            <Link
              to={"/catalog/" + productNumber}
              aria-label={"Описание товара " + productNumber}
            >
              <SkeletonLines />
            </Link>
            <div className="flex items-center gap-3">
              <QuantityPlaceholder />
              <SkeletonBlock className="size-5" />
            </div>
          </div>
          <SkeletonBlock className="col-start-2 h-4 w-16 mobile:col-auto" />
        </div>
      ))}
    </div>
  );
}
