import { AnimateIcon } from "@animate-ui/react/icons";
import { useState } from "react";
import { Menu } from "@/shared/ui/animated-icons/menu";

import { Logo } from "@/shared/ui/logo";
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetTrigger,
} from "@/shared/ui/sheet";
import { AdminNavigation, AdminAccount } from "@/widgets/admin-navigation";

export function AdminMobileMenu() {
  const [isOpen, setIsOpen] = useState(false);
  return (
    <Sheet open={isOpen} onOpenChange={setIsOpen}>
      <AnimateIcon animateOnHover animateOnTap asChild>
        <SheetTrigger
          aria-label="Открыть меню администратора"
          className="icon-link"
        >
          <Menu size={22} />
        </SheetTrigger>
      </AnimateIcon>
      <SheetContent
        side="left"
        className="w-[260px]! gap-7 overflow-y-auto px-4 py-6"
      >
        <Logo />
        <SheetTitle className="text-sm font-normal text-muted-foreground">
          Управление
        </SheetTitle>
        <AdminNavigation onNavigate={() => setIsOpen(false)} />
        <AdminAccount onNavigate={() => setIsOpen(false)} />
      </SheetContent>
    </Sheet>
  );
}
