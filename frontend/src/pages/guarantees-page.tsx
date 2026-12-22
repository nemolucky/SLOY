import { AnimateIcon } from "@animate-ui/react/icons";
import { Plus } from "@/shared/ui/animated-icons/plus";

import { SkeletonLines } from "@/shared/ui/wireframe";

export function GuaranteesPage() {
  return (
    <div className="narrow page pt-10">
      <h1 className="mb-3.5">Условия и гарантии</h1>
      <SkeletonLines count={3} className="mb-9 max-w-150" />
      {[
        "Изготовление на заказ",
        "Доставка",
        "Самовывоз",
        "Согласование заказа",
        "Оплата",
        "Условия и гарантии",
      ].map((title, sectionIndex) => (
        <details
          key={title}
          open={sectionIndex === 0 || undefined}
          className="group border-b"
        >
          <AnimateIcon animateOnHover animateOnTap asChild>
            <summary className="flex min-h-16 list-none text-[19px] items-center justify-between gap-4 py-5 [&::-webkit-details-marker]:hidden">
              {title}
              <Plus size={18} className="shrink-0 group-open:rotate-45" />
            </summary>
          </AnimateIcon>
          <SkeletonLines count={4} className="pb-6" />
        </details>
      ))}
    </div>
  );
}
