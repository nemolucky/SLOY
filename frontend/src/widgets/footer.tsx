import { Link } from "react-router";

import { SkeletonBlock, SkeletonLines } from "@/shared/ui/wireframe";

export function Footer() {
  return (
    <footer className="mt-10 border-t pt-12 pb-8">
      <div className="wrap">
        <Link
          to="/"
          className="mb-8 block border-b pb-5 font-serif text-[clamp(72px,12vw,160px)] leading-[.85] tracking-[-.06em]"
        >
          слой.
        </Link>
        <div className="mb-10 grid grid-cols-2 gap-5 tablet:grid-cols-4 tablet:gap-8">
          <div>
            <h2 className="mb-3 text-[13px] font-normal text-muted-foreground">
              О нас
            </h2>
            <div className="grid gap-2.5 text-sm">
              <Link to="/about">О кондитерской</Link>
              <Link to="/guarantees">Условия и гарантии</Link>
            </div>
          </div>
          <div>
            <h2 className="mb-3 text-[13px] font-normal text-muted-foreground">
              Десерты
            </h2>
            <div className="grid gap-2.5 text-sm">
              <Link to="/catalog">Каталог</Link>
              <Link to="/custom">Индивидуальный торт</Link>
            </div>
          </div>
          <div>
            <h2 className="mb-3 text-[13px] font-normal text-muted-foreground">
              Покупателям
            </h2>
            <div className="grid gap-2.5 text-sm">
              <Link to="/cart">Корзина</Link>
              <Link to="/orders">Мои заказы</Link>
              <Link to="/profile">Профиль</Link>
            </div>
          </div>
          <div>
            <h2 className="mb-3 text-[13px] font-normal text-muted-foreground">
              Управление
            </h2>
            <div className="grid gap-2.5 text-sm">
              <Link to="/admin">Панель кондитера</Link>
              <Link to="/admin/catalog">Товары</Link>
              <Link to="/admin/categories">Категории</Link>
            </div>
          </div>
        </div>
        <div className="flex flex-wrap justify-between gap-4">
          <SkeletonBlock className="h-2 w-24" />
          <SkeletonLines className="max-w-64" count={1} />
        </div>
      </div>
    </footer>
  );
}
