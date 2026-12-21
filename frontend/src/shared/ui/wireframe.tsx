import { Link } from "react-router";
import { Skeleton } from "./skeleton";
import { buttonVariants } from "./button";
import { cn } from "@/shared/lib/utils";
export function Action({
  to,
  label,
  outline = false,
}: {
  to: string;
  label: string;
  outline?: boolean;
}) {
  return (
    <Link
      to={to}
      className={cn(
        buttonVariants({ variant: outline ? "outline" : "default" }),
        "h-11 rounded-full px-5 hover:no-underline",
      )}
    >
      {label}
    </Link>
  );
}
export function Block({ className }: { className?: string }) {
  return (
    <Skeleton
      aria-hidden
      className={cn("h-3 animate-none rounded-lg", className)}
    />
  );
}
export function Lines() {
  return (
    <div className="grid flex-1 gap-3">
      <Block className="w-3/4" />
      <Block className="h-2 w-1/2" />
    </div>
  );
}
export function Fields({ labels }: { labels: string[] }) {
  return labels.map((label) => (
    <div key={label} className="grid gap-2 text-sm">
      {label}
      <Block className="h-11 border bg-stone-50" />
    </div>
  ));
}
