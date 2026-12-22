import { AnimateIcon } from "@animate-ui/react/icons";
import { ChevronDown } from "@/shared/ui/animated-icons/chevron-down";

import { SkeletonBlock } from "@/shared/ui/wireframe";

interface CategoryTreeProps {
  onCreate: () => void;
  onEdit: () => void;
}

export function CategoryTree({ onCreate, onEdit }: CategoryTreeProps) {
  return (
    <div className="grid gap-2.5">
      {[0, 1, 2].map((categoryIndex) => (
        <div
          key={categoryIndex}
          className="overflow-hidden rounded-[14px] border bg-card"
        >
          <div className="flex flex-wrap items-center justify-between gap-3 px-4 py-3.5">
            <SkeletonBlock className="h-4 w-28" />
            <div className="flex flex-wrap gap-3">
              <button
                type="button"
                onClick={() => onCreate()}
                className="min-h-11 text-xs"
              >
                + Подкатегория
              </button>
              <button
                type="button"
                onClick={() => onEdit()}
                className="min-h-11 text-xs"
              >
                Изменить
              </button>
            </div>
          </div>
          <details
            open={categoryIndex === 0 || undefined}
            className="group px-3 pb-3 mobile:px-4"
          >
            <AnimateIcon animateOnHover animateOnTap asChild>
              <summary
                aria-label="Показать подкатегории"
                className="flex min-h-11 list-none items-center gap-2 rounded-lg px-2 text-sm [&::-webkit-details-marker]:hidden"
              >
                <ChevronDown
                  size={16}
                  className="-rotate-90 group-open:rotate-0"
                />
                <SkeletonBlock className="h-2 w-20" />
              </summary>
            </AnimateIcon>
            <div className="grid gap-2 pl-3 mobile:pl-5">
              {[1, 2].map((subcategoryIndex) => (
                <div
                  key={subcategoryIndex}
                  className="flex items-center justify-between gap-3 rounded-[10px] bg-surface px-3.5 py-2"
                >
                  <SkeletonBlock className="h-2 w-1/2" />
                  <button
                    type="button"
                    onClick={() => onEdit()}
                    className="min-h-11 text-xs"
                  >
                    Изменить
                  </button>
                </div>
              ))}
            </div>
          </details>
        </div>
      ))}
    </div>
  );
}
