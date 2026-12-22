import { Link } from "react-router";

import { ActionLink } from "@/shared/ui/action-link";
import {
  SkeletonBlock,
  SkeletonLines,
  QuantityPlaceholder,
} from "@/shared/ui/wireframe";

export function ProductPage() {
  return (
    <>
      <nav
        aria-label="Хлебные крошки"
        className="mt-6 mb-5 flex items-center gap-2 text-[13px] leading-[1.45] text-muted-foreground"
      >
        <Link to="/catalog">← Каталог</Link>
        <span aria-hidden="true">/</span>
        <SkeletonBlock className="h-2 w-20" />
      </nav>
      <div className="grid items-start gap-7 pb-18 tablet:grid-cols-2 tablet:gap-11">
        <div>
          <SkeletonBlock className="mb-3 aspect-square h-auto w-full rounded-card" />
          <div className="flex gap-2.5">
            {[1, 2].map((photoNumber) => (
              <SkeletonBlock
                key={photoNumber}
                className="size-19 rounded-xl first:border-2 first:border-primary"
              />
            ))}
          </div>
        </div>
        <div className="stack gap-6">
          <div className="grid gap-3">
            <h1 className="text-[clamp(34px,4vw,52px)]">Десерт</h1>
            <div className="flex items-center gap-4">
              <SkeletonBlock className="h-6 w-24" />
              <SkeletonBlock className="h-3 w-28" />
            </div>
          </div>
          <SkeletonLines count={3} />
          <div className="flex flex-wrap items-center gap-3.5">
            <QuantityPlaceholder />
            <ActionLink
              to="/cart"
              label="В корзину"
              className="min-w-40 flex-1"
            />
          </div>
          <div className="rounded-r-xl border-l-2 border-border-strong bg-surface px-4 py-3.5">
            <SkeletonLines count={2} className="h-10 items-center" />
          </div>
          <section>
            <h2 className="mb-3 text-sm font-normal text-muted-foreground">
              Пищевая ценность на 100 г
            </h2>
            <div className="grid grid-cols-4 gap-2.5">
              {["Ккал", "Белки", "Жиры", "Углеводы"].map((label) => (
                <div
                  key={label}
                  className="grid justify-items-center gap-2 rounded-xl bg-surface px-1 py-3"
                >
                  <SkeletonBlock className="h-4 w-8" />
                  <span className="text-xs text-muted-foreground">{label}</span>
                </div>
              ))}
            </div>
          </section>
        </div>
      </div>
    </>
  );
}
