import { Link } from "react-router";

import { Logo } from "@/shared/ui/logo";
import { ActionLink } from "@/shared/ui/action-link";
import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";

export function VerifyPage() {
  return (
    <section className="stack gap-6 rounded-card border px-8 py-9">
      <div className="stack gap-2">
        <Logo />
        <h1 className="section-heading mt-2">Введите код</h1>
        <SkeletonLines />
      </div>
      <div>
        <div
          aria-hidden="true"
          className="my-4 grid grid-cols-6 gap-1.5 mobile:gap-2"
        >
          {Array.from({ length: 6 }, (_, digitIndex) => (
            <SkeletonBlock
              key={digitIndex}
              className="h-13 w-full rounded-xl border bg-surface"
            />
          ))}
        </div>
        <SkeletonBlock className="h-2 w-3/4" />
      </div>
      <ActionLink to="/profile" label="Подтвердить" />
      <div className="flex flex-wrap items-center justify-between gap-3 text-sm">
        <SkeletonBlock className="h-2 w-32" />
        <Link to="/login" className="text-muted-foreground">
          Изменить почту
        </Link>
      </div>
    </section>
  );
}
