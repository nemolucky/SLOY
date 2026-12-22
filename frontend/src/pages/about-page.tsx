import { ActionLink } from "@/shared/ui/action-link";
import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";

export function AboutPage() {
  return (
    <div>
      <section className="pt-10 pb-8">
        <h1>О кондитерской слой.</h1>
        <SkeletonLines
          count={3}
          className="mt-4 h-[87px] max-w-170 items-center tablet:h-[58px]"
        />
      </section>
      <SkeletonBlock className="my-7 mb-10 aspect-[16/7] h-auto w-full rounded-card" />
      <div className="mb-14 grid gap-12 tablet:grid-cols-2">
        {["Внимание к каждому слою", "Прямой диалог с кондитером"].map(
          (title) => (
            <section key={title} className="stack gap-4">
              <h2 className="section-heading">{title}</h2>
              <SkeletonLines count={5} />
            </section>
          ),
        )}
      </div>
      <div className="flex flex-wrap gap-3.5 pb-16">
        <ActionLink to="/catalog" label="Перейти в каталог" />
        <ActionLink
          to="/custom"
          label="Заказать индивидуальный торт"
          variant="outline"
        />
      </div>
    </div>
  );
}
