import { ActionLink } from "@/shared/ui/action-link";
import { SkeletonLines, SkeletonBlock } from "@/shared/ui/wireframe";

export function CustomCakePromo() {
  return (
    <section className="mt-6 mb-10 grid gap-4.5 tablet:grid-cols-2">
      <SkeletonBlock className="h-full min-h-90 w-full rounded-card" />
      <div className="flex min-w-0 flex-col justify-between gap-6 rounded-card bg-surface p-6 mobile:p-11">
        <div className="stack">
          <h2 className="font-serif text-[clamp(40px,5vw,68px)] leading-none tracking-[-.03em]">
            Индивидуальный торт
          </h2>
          <SkeletonLines
            count={4}
            className="h-[93px] max-w-110 items-center tablet:h-[70px]"
          />
        </div>
        <ActionLink
          to="/custom"
          label="Заказать индивидуальный торт"
          className="self-start"
        />
      </div>
    </section>
  );
}
