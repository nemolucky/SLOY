import { AnimateIcon } from "@animate-ui/react/icons";
import { Link } from "react-router";
import { ChevronRight } from "@/shared/ui/animated-icons/chevron-right";
import { LogOut } from "@/shared/ui/animated-icons/log-out";

import { ActionLink } from "@/shared/ui/action-link";
import { SkeletonBlock } from "@/shared/ui/wireframe";

export function ProfilePage() {
  return (
    <div className="narrow page pt-9">
      <div className="page-heading mb-7">
        <h1>Профиль</h1>
        <ActionLink
          to="/profile/edit"
          label="Редактировать"
          variant="outline"
        />
      </div>
      <div className="stack gap-8">
        <div className="panel">
          {["Имя", "Электронная почта", "Телефон", "Telegram"].map((label) => (
            <div key={label} className="grid gap-2">
              <span className="text-sm text-muted-foreground">{label}</span>
              <SkeletonBlock className="w-3/5 max-w-72" />
            </div>
          ))}
        </div>
        <nav aria-label="Личный кабинет" className="grid gap-2">
          {[
            ["/orders", "Мои заказы"],
            ["/about", "О нас"],
            ["/guarantees", "Условия и гарантии"],
            ["/admin", "Панель кондитера"],
          ].map(([to, label]) => (
            <AnimateIcon key={to} animateOnHover animateOnTap asChild>
              <Link
                to={to}
                className="flex items-center justify-between gap-3 rounded-[14px] border px-5 py-4"
              >
                <span>{label}</span>
                <ChevronRight size={18} className="shrink-0" />
              </Link>
            </AnimateIcon>
          ))}
        </nav>
        <AnimateIcon animateOnHover animateOnTap asChild>
          <Link
            to="/login"
            className="flex min-h-11 items-center gap-2 self-start text-sm"
          >
            <LogOut size={18} />
            Выйти из аккаунта
          </Link>
        </AnimateIcon>
        <div aria-hidden="true" className="grid gap-3 border-t pt-6">
          <SkeletonBlock className="h-4 w-36" />
          <SkeletonBlock className="h-2 w-3/4" />
        </div>
      </div>
    </div>
  );
}
