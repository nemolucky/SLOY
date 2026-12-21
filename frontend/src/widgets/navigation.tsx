import { Link, NavLink } from "react-router";
import { useState } from "react";
import { Menu } from "lucide-react";
import { admin, shop } from "@/shared/config/navigation";
import {
  Sheet,
  SheetContent,
  SheetTitle,
  SheetTrigger,
} from "@/shared/ui/sheet";
export function Logo() {
  return (
    <Link className="logo" to="/">
      слой.
    </Link>
  );
}
export function ShopNav() {
  return (
    <nav
      aria-label="Магазин"
      className="fixed inset-x-0 bottom-0 z-10 flex justify-around border-t bg-white pb-[env(safe-area-inset-bottom)] md:static md:gap-7 md:border-none"
    >
      {shop.map(({ to, label, icon: Icon }) => (
        <NavLink
          key={to}
          to={to}
          className="flex flex-1 flex-col items-center gap-1 py-3 text-[10px] font-medium whitespace-nowrap text-neutral-500 aria-[current=page]:text-black md:flex-row md:gap-2 md:text-base md:text-neutral-800 md:aria-[current=page]:underline"
        >
          <Icon size={20} strokeWidth={1.6} />
          {label}
        </NavLink>
      ))}
    </nav>
  );
}
export function AdminNav({ close }: { close?: () => void }) {
  return (
    <nav aria-label="Управление" className="flex flex-col gap-1">
      {admin.map(({ to, label, icon: Icon }) => (
        <NavLink
          key={to}
          end={to === "/admin"}
          onClick={close}
          to={to}
          className="flex items-center gap-3 rounded-xl p-3 text-sm hover:bg-accent aria-[current=page]:bg-black aria-[current=page]:text-white"
        >
          <Icon size={18} />
          {label}
        </NavLink>
      ))}
    </nav>
  );
}
export function AdminMenu() {
  const [open, setOpen] = useState(false);
  return (
    <Sheet open={open} onOpenChange={setOpen}>
      <SheetTrigger aria-label="Меню" className="p-2 lg:hidden">
        <Menu />
      </SheetTrigger>
      <SheetContent side="left" className="overflow-auto p-5">
        <SheetTitle>Управление</SheetTitle>
        <AdminNav close={() => setOpen(false)} />
      </SheetContent>
    </Sheet>
  );
}
