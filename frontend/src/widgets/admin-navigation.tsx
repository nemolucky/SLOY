import { AnimateIcon } from "@animate-ui/react/icons";
import { Link, NavLink } from "react-router";

import { ADMIN_NAVIGATION_ITEMS } from "@/shared/config/navigation";
import { SkeletonBlock } from "@/shared/ui/wireframe";

interface AdminNavigationProps {
  onNavigate?: () => void;
}

interface AdminAccountProps {
  onNavigate?: () => void;
}

export function AdminNavigation({ onNavigate }: AdminNavigationProps) {
  return (
    <nav aria-label="Управление" className="flex flex-1 flex-col gap-1">
      {ADMIN_NAVIGATION_ITEMS.map(({ to, label, icon: Icon }) => (
        <AnimateIcon key={to} animateOnHover animateOnTap asChild>
          <NavLink
            end={to === "/admin"}
            onClick={onNavigate}
            to={to}
            className="flex min-h-11 items-center gap-3 rounded-xl px-3.5 py-2.75 text-sm text-label-foreground hover:bg-accent aria-[current=page]:bg-primary aria-[current=page]:text-primary-foreground"
          >
            <Icon size={18} />
            {label}
          </NavLink>
        </AnimateIcon>
      ))}
    </nav>
  );
}

export function AdminAccount({ onNavigate }: AdminAccountProps) {
  return (
    <div className="grid gap-3 border-t pt-4 text-sm">
      <SkeletonBlock className="w-32" />
      <Link onClick={onNavigate} to="/" className="text-muted-foreground">
        ← Вернуться в магазин
      </Link>
      <Link onClick={onNavigate} to="/login" className="text-muted-foreground">
        Выйти
      </Link>
    </div>
  );
}
