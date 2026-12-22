import {
  Grid2X2,
  CakeSlice,
  ShoppingBag,
  ClipboardList,
  User,
  CalendarDays,
  Settings,
  Layers,
  LayoutDashboard,
} from "lucide-react";
export const BOTTOM_NAVIGATION_ITEMS = [
  { to: "/catalog", label: "Каталог", icon: Grid2X2 },
  { to: "/custom", label: "На заказ", icon: CakeSlice },
  { to: "/cart", label: "Корзина", icon: ShoppingBag },
  { to: "/orders", label: "Заказы", icon: ClipboardList },
  { to: "/profile", label: "Профиль", icon: User },
];
export const ADMIN_NAVIGATION_ITEMS = [
  { to: "/admin", label: "Обзор", icon: LayoutDashboard },
  { to: "/admin/orders", label: "Заказы", icon: ClipboardList },
  { to: "/admin/catalog", label: "Товары", icon: Grid2X2 },
  { to: "/admin/categories", label: "Категории", icon: Layers },
  { to: "/admin/calendar", label: "Календарь", icon: CalendarDays },
  { to: "/admin/settings", label: "Настройки", icon: Settings },
];

export const HEADER_NAVIGATION_ITEMS = [
  { to: "/catalog", label: "Каталог" },
  { to: "/custom", label: "На заказ" },
  { to: "/about", label: "О нас" },
  { to: "/guarantees", label: "Гарантии" },
];
