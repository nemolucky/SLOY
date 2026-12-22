import { ChevronDown, Minus, Plus, Search } from "lucide-react";

import { Skeleton } from "@/shared/ui/skeleton";
import { cn } from "@/shared/lib/utils";

interface SkeletonBlockProps {
  className?: string;
}

interface SkeletonLinesProps {
  count?: number;
  className?: string;
}

interface FieldPlaceholderProps {
  label: string;
  multiline?: boolean;
  className?: string;
}

interface FieldPlaceholdersProps {
  labels: string[];
}

interface FilterBarPlaceholderProps {
  className?: string;
}

export function SkeletonBlock({ className }: SkeletonBlockProps) {
  return (
    <Skeleton
      aria-hidden="true"
      className={cn("h-3 shrink-0 animate-none rounded bg-muted", className)}
    />
  );
}

export function SkeletonLines({ count = 2, className }: SkeletonLinesProps) {
  return (
    <div
      aria-hidden="true"
      className={cn("grid min-w-0 flex-1 gap-3", className)}
    >
      {Array.from({ length: count }, (_, index) => (
        <SkeletonBlock
          key={index}
          className={cn(
            index % 2 === 0 ? "w-3/4" : "h-2 w-[90%]",
            index === count - 1 && "h-2 w-1/2",
          )}
        />
      ))}
    </div>
  );
}

export function FieldPlaceholder({
  label,
  multiline = false,
  className,
}: FieldPlaceholderProps) {
  return (
    <div
      className={cn(
        "grid min-w-0 gap-1.5 text-[13px] text-label-foreground",
        className,
      )}
    >
      <span>{label}</span>
      <SkeletonBlock
        className={cn(
          "h-11.5 w-full rounded-input border bg-accent",
          multiline && "h-27.5",
        )}
      />
    </div>
  );
}

export function FieldPlaceholders({ labels }: FieldPlaceholdersProps) {
  return labels.map((label) => <FieldPlaceholder key={label} label={label} />);
}

export function FilterBarPlaceholder({ className }: FilterBarPlaceholderProps) {
  return (
    <div
      aria-hidden="true"
      className={cn("flex min-w-0 flex-wrap gap-3", className)}
    >
      <div className="flex h-11.5 min-w-0 basis-full items-center gap-3 rounded-input border bg-card px-4 mobile:min-w-50 mobile:flex-1 mobile:basis-0">
        <Search size={18} className="shrink-0 text-muted-foreground" />
        <SkeletonBlock className="w-1/2" />
      </div>
      {[0, 1].map((filterIndex) => (
        <div
          key={filterIndex}
          className="flex h-11.5 min-w-0 flex-1 items-center justify-between gap-4 rounded-input border bg-card px-4 mobile:max-w-48"
        >
          <SkeletonBlock className="w-2/3" />
          <ChevronDown size={16} className="shrink-0" />
        </div>
      ))}
    </div>
  );
}

export function FilterChipsPlaceholder() {
  return (
    <div aria-hidden="true" className="flex flex-wrap gap-2">
      {[64, 88, 104, 92].map((width, index) => (
        <div
          key={index}
          style={{ width }}
          className={cn(
            "flex h-10 items-center rounded-full border px-4",
            index === 0 && "border-primary bg-primary",
          )}
        >
          <SkeletonBlock
            className={cn("h-2 w-full", index === 0 && "bg-primary-muted")}
          />
        </div>
      ))}
    </div>
  );
}

export function QuantityPlaceholder() {
  return (
    <div
      aria-hidden="true"
      className="inline-flex h-11 shrink-0 items-center rounded-full border"
    >
      <Minus size={16} className="mx-3" />
      <SkeletonBlock className="h-3 w-5" />
      <Plus size={16} className="mx-3" />
    </div>
  );
}
