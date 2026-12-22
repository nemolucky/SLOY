import { ImagePlus, Send } from "lucide-react";

import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";
import { cn } from "@/shared/lib/utils";

interface OrderChatProps {
  view: "customer" | "admin";
  className?: string;
}

export function OrderChat({ view, className }: OrderChatProps) {
  return (
    <section
      id="order-chat"
      role="tabpanel"
      aria-labelledby="tab-chat"
      className={cn(
        "flex h-[calc(100dvh-280px)] min-h-70 min-w-0 flex-col overflow-hidden rounded-card border bg-card tablet:h-170 tablet:max-h-[calc(100dvh-var(--header-height)-64px)]",
        className,
      )}
    >
      <div className="grid gap-2 border-b p-3 mobile:px-5 mobile:py-4">
        <h2 className="text-base">
          {view === "admin" ? "Переписка с клиентом" : "Чат с кондитером"}
        </h2>
        <SkeletonBlock className="h-2 w-32" />
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto bg-surface p-3 mobile:p-5">
        {[1, 2, 3, 4].map((messageNumber) => (
          <div
            key={messageNumber}
            className={cn(
              "grid w-[78%] max-w-90 gap-2",
              messageNumber % 2 === 0 && "self-end",
            )}
          >
            <div
              className={cn(
                "rounded-2xl rounded-bl-sm border bg-card px-3.75 py-2.75",
                messageNumber % 2 === 0 &&
                  "rounded-bl-2xl rounded-br-sm bg-secondary-emphasis",
              )}
            >
              <SkeletonLines count={messageNumber === 3 ? 3 : 2} />
              {messageNumber === 3 && (
                <SkeletonBlock className="mt-3 aspect-[4/3] h-auto w-full max-w-55 rounded-[10px]" />
              )}
            </div>
            <SkeletonBlock className="h-1.5 w-12" />
          </div>
        ))}
      </div>
      <div
        aria-hidden="true"
        className="flex items-center gap-2.5 border-t p-3 mobile:px-4"
      >
        <ImagePlus size={20} className="shrink-0 text-muted-foreground" />
        <SkeletonBlock className="h-11 min-w-0 shrink rounded-input border bg-surface grow" />
        <div className="flex size-11 shrink-0 items-center justify-center rounded-button bg-secondary-emphasis">
          <Send size={18} />
        </div>
      </div>
    </section>
  );
}
