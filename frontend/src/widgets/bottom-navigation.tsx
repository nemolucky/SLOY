import { AnimateIcon } from "@animate-ui/react/icons";
import { Link, useLocation } from "react-router";

import { BOTTOM_NAVIGATION_ITEMS } from "@/shared/config/navigation";
import { isShopRouteActive } from "@/shared/lib/navigation";

export function BottomNavigation() {
  const { pathname } = useLocation();
  return (
    <nav
      aria-label="Мобильная навигация"
      className="fixed inset-x-0 bottom-0 z-50 border-t bg-background pb-[env(safe-area-inset-bottom)] tablet:hidden"
    >
      <div className="grid h-(--bottom-navigation-height) grid-cols-5">
        {BOTTOM_NAVIGATION_ITEMS.map(({ to, label, icon: Icon }) => (
          <AnimateIcon key={to} animateOnHover animateOnTap asChild>
            <Link
              to={to}
              aria-current={
                isShopRouteActive(pathname, to) ? "page" : undefined
              }
              className="flex min-w-0 flex-col items-center justify-center gap-1 text-[10px] text-muted-foreground aria-[current=page]:text-navigation-active"
            >
              <Icon size={20} strokeWidth={1.6} />
              {label}
            </Link>
          </AnimateIcon>
        ))}
      </div>
    </nav>
  );
}
