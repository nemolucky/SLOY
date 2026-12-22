import { AnimateIcon } from "@animate-ui/react/icons";
import { Link, useLocation } from "react-router";
import { ShoppingBag } from "@/shared/ui/animated-icons/shopping-bag";
import { User } from "@/shared/ui/animated-icons/user";

import { HEADER_NAVIGATION_ITEMS } from "@/shared/config/navigation";
import { isShopRouteActive } from "@/shared/lib/navigation";
import { ThemeSwitcher } from "@/shared/ui/theme-switcher";
import { Logo } from "@/shared/ui/logo";

export function Header() {
  const { pathname } = useLocation();
  return (
    <header className="sticky top-0 z-40 h-(--header-height) border-b bg-background/95 backdrop-blur-sm">
      <div className="wrap flex h-full items-center justify-between gap-3">
        <div className="flex items-center gap-5 tablet:gap-[clamp(24px,3vw,48px)]">
          <div className="tablet:[&_.logo]:text-[34px]">
            <Logo />
          </div>
          <nav
            aria-label="Основная навигация"
            className="hidden items-center gap-4 tablet:flex table:gap-[clamp(18px,2.2vw,34px)]"
          >
            {HEADER_NAVIGATION_ITEMS.map(({ to, label }) => (
              <Link
                key={to}
                to={to}
                aria-current={
                  isShopRouteActive(pathname, to) ? "page" : undefined
                }
                className="py-2 text-[17px] whitespace-nowrap text-muted-foreground hover:text-foreground aria-[current=page]:text-primary aria-[current=page]:underline aria-[current=page]:underline-offset-8 table:text-lg"
              >
                {label}
              </Link>
            ))}
          </nav>
        </div>
        <div className="flex items-center gap-1 tablet:gap-3">
          <ThemeSwitcher />
          <Link
            to="/admin"
            className="hidden rounded-full border px-4 py-2 text-[15px] text-muted-foreground tablet:block"
          >
            Управление
          </Link>
          <AnimateIcon animateOnHover animateOnTap asChild>
            <Link to="/profile" aria-label="Профиль" className="icon-link">
              <User size={24} strokeWidth={1.6} />
            </Link>
          </AnimateIcon>
          <AnimateIcon animateOnHover animateOnTap asChild>
            <Link to="/cart" aria-label="Корзина" className="icon-link">
              <ShoppingBag size={24} strokeWidth={1.6} />
            </Link>
          </AnimateIcon>
        </div>
      </div>
    </header>
  );
}
