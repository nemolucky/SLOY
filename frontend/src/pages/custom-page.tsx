import { ImagePlus } from "lucide-react";

import { ActionLink } from "@/shared/ui/action-link";
import {
  SkeletonBlock,
  FieldPlaceholder,
  SkeletonLines,
} from "@/shared/ui/wireframe";

export function CustomPage() {
  return (
    <div className="page grid gap-4.5 tablet:grid-cols-2">
      <SkeletonBlock className="min-h-120 w-full rounded-card tablet:h-full" />
      <section className="flex min-w-0 flex-col justify-between gap-6 rounded-card bg-surface p-6 mobile:p-11">
        <div className="stack gap-4">
          <h1>Индивидуальный торт</h1>
          <SkeletonLines
            count={3}
            className="h-[116px] items-center mobile:h-[70px] tablet:h-[47px]"
          />
          <FieldPlaceholder
            label="Расскажите о ваших пожеланиях *"
            multiline
            className="[&_[data-slot=skeleton]]:min-h-35"
          />
          <FieldPlaceholder label="Ориентировочный бюджет (необязательно)" />
          <div className="grid gap-1.5 text-[13px] text-label-foreground">
            <span>Референсы (необязательно)</span>
            <div
              aria-hidden="true"
              className="flex flex-wrap items-center gap-3"
            >
              <div className="flex h-10 w-36 items-center gap-3 rounded-xl border px-3">
                <ImagePlus size={18} />
                <SkeletonBlock className="w-20" />
              </div>
              <SkeletonBlock className="h-2 w-20" />
            </div>
          </div>
        </div>
        <ActionLink to="/orders/101" label="Отправить заявку" />
      </section>
    </div>
  );
}
