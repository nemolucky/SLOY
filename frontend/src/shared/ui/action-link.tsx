import { Link } from "react-router";

import { buttonVariants } from "@/shared/ui/button";
import { cn } from "@/shared/lib/utils";

interface ActionLinkProps {
  to: string;
  label: string;
  variant?: "default" | "outline";
  className?: string;
}

export function ActionLink({
  to,
  label,
  variant = "default",
  className,
}: ActionLinkProps) {
  return (
    <Link
      to={to}
      className={cn(
        buttonVariants({ variant }),
        "h-auto min-h-11 max-w-full rounded-[var(--radius-button)] px-5.5 py-2.5 text-center text-[15px] leading-[1.45] font-normal whitespace-normal",
        className,
      )}
    >
      {label}
    </Link>
  );
}
