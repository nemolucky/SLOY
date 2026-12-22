import { Link } from "react-router";

import { ActionLink } from "@/shared/ui/action-link";
import {
  SkeletonBlock,
  FilterBarPlaceholder,
  SkeletonLines,
} from "@/shared/ui/wireframe";

export function AdminProductsPage() {
  return (
    <div className="stack gap-6">
      <div className="page-heading">
        <h1>Товары</h1>
        <ActionLink to="/admin/catalog/create" label="Добавить товар" />
      </div>
      <FilterBarPlaceholder />
      <div className="table-card hidden table:block">
        <table className="data-table" aria-label="Товары">
          <thead>
            <tr>
              <th scope="col" className="w-[28%]">
                Товар
              </th>
              {[
                ["Категория", "23%"],
                ["Цена", "9%"],
                ["Ед.", "8%"],
                ["Статус", "14%"],
                ["Действия", "18%"],
              ].map(([label, width]) => (
                <th key={label} scope="col" style={{ width }}>
                  {label}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {Array.from({ length: 8 }, (_, productIndex) => (
              <tr key={productIndex}>
                <td>
                  <Link
                    to={"/admin/catalog/" + (productIndex + 1) + "/edit"}
                    aria-label={"Редактировать товар " + (productIndex + 1)}
                    className="flex items-center gap-3"
                  >
                    <SkeletonBlock className="size-10.5 rounded-lg" />
                    <SkeletonLines count={1} />
                  </Link>
                </td>
                {[0, 1, 2, 3].map((columnIndex) => (
                  <td key={columnIndex}>
                    <SkeletonBlock
                      className={
                        columnIndex === 3
                          ? "h-6 w-18 max-w-full rounded-full"
                          : "h-2 w-3/4"
                      }
                    />
                  </td>
                ))}
                <td>
                  <Link
                    to={"/admin/catalog/" + (productIndex + 1) + "/edit"}
                    className="text-xs underline underline-offset-4"
                  >
                    Изменить
                  </Link>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="grid gap-2 table:hidden">
        {Array.from({ length: 8 }, (_, productIndex) => (
          <Link
            key={productIndex}
            to={"/admin/catalog/" + (productIndex + 1) + "/edit"}
            aria-label={"Редактировать товар " + (productIndex + 1)}
            className="flex min-w-0 items-center gap-3 rounded-[14px] border bg-card p-4"
          >
            <SkeletonBlock className="size-16 rounded-xl" />
            <SkeletonLines count={3} />
            <div className="grid justify-items-end gap-3">
              <SkeletonBlock className="h-6 w-16 rounded-full" />
              <span className="text-xs">Изменить</span>
            </div>
          </Link>
        ))}
      </div>
    </div>
  );
}
