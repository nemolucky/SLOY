import { ActionLink } from "@/shared/ui/action-link";
import { SkeletonLines, SkeletonBlock } from "@/shared/ui/wireframe";

export function HomeHero() {
  return (
    <section className="grid items-end gap-7 pt-6 pb-8 mobile:pt-9 mobile:pb-12 tablet:grid-cols-2">
      <div>
        <h1 className="mb-4 text-[clamp(38px,10vw,58px)] leading-[1.04] tracking-[-.04em] mobile:mb-6 mobile:text-[clamp(44px,6vw,92px)]">
          Особенное
          <br />в каждом слое.
        </h1>
        <SkeletonLines
          count={3}
          className="mb-4.5 h-[65px] max-w-110 items-center gap-3 mobile:mb-7 mobile:h-[74px]"
        />
        <div className="flex flex-wrap items-center gap-2 mobile:gap-3.5">
          <ActionLink
            to="/catalog"
            label="Смотреть каталог"
            className="flex-[1_1_140px] px-2.5 mobile:flex-none mobile:px-6"
          />
          <ActionLink
            to="/custom"
            label="Индивидуальный торт"
            variant="outline"
            className="flex-[1_1_140px] px-2.5 mobile:flex-none mobile:px-6"
          />
        </div>
      </div>
      <SkeletonBlock className="aspect-[4/3] h-auto w-full rounded-card" />
    </section>
  );
}
