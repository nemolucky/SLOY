import { ChevronLeft, ChevronRight } from "lucide-react";

import { SkeletonBlock } from "@/shared/ui/wireframe";

export function AdminCalendarPage() {
  return (
    <div className="stack gap-8">
      <h1>Календарь</h1>
      <div className="admin-panel gap-5 p-3 mobile:p-6">
        <div className="flex items-center justify-between gap-3">
          <SkeletonBlock className="h-6 w-36" />
          <div aria-hidden="true" className="flex gap-3">
            <ChevronLeft size={20} />
            <ChevronRight size={20} />
          </div>
        </div>
        <div className="grid grid-cols-7 gap-1 text-center text-xs mobile:text-sm">
          {["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"].map((weekday) => (
            <span className="py-2 text-muted-foreground" key={weekday}>
              {weekday}
            </span>
          ))}
          {Array.from({ length: 35 }, (_, dayIndex) => (
            <div
              key={dayIndex}
              className="flex h-20 min-w-0 flex-col items-start gap-2 rounded-lg border p-1 mobile:h-28 mobile:p-3"
            >
              <SkeletonBlock className="h-2 w-3" />
              {dayIndex % 4 === 0 && (
                <SkeletonBlock className="mt-1 h-4 w-full rounded-sm" />
              )}
              {dayIndex % 9 === 0 && (
                <SkeletonBlock className="h-4 w-full rounded-sm" />
              )}
            </div>
          ))}
        </div>
      </div>
    </div>
  );
}
