import { Link } from "react-router";

import { cn } from "@/shared/lib/utils";
import { ActionLink } from "@/shared/ui/action-link";
import {
  SkeletonBlock,
  FieldPlaceholder,
  FieldPlaceholders,
  SkeletonLines,
} from "@/shared/ui/wireframe";

interface AdminProductFormPageProps {
  mode?: "create" | "edit";
}

export function AdminProductFormPage({
  mode = "create",
}: AdminProductFormPageProps) {
  const isEditing = mode === "edit";
  return (
    <div className="stack max-w-190 gap-6">
      <div className="page-heading">
        <h1>{isEditing ? "Редактирование товара" : "Новый товар"}</h1>
        <Link to="/admin/catalog" className="text-sm">
          Отмена
        </Link>
      </div>
      <section className="admin-panel">
        <h2 className="text-base">Основная информация</h2>
        <FieldPlaceholder label="Название *" />
        <FieldPlaceholder label="Описание *" multiline />
        <div className="grid grid-cols-2 gap-3.5">
          <FieldPlaceholders labels={["Цена (₽) *", "Единица продажи"]} />
        </div>
        <div aria-hidden="true" className="flex items-center gap-3">
          <SkeletonBlock className="size-4.5 border" />
          <SkeletonBlock className="h-2 w-3/4" />
        </div>
      </section>
      <section className="admin-panel">
        <h2 className="text-base">Категории</h2>
        {[0, 1, 2, 3, 4].map((placeholderIndex) => (
          <div
            key={placeholderIndex}
            aria-hidden="true"
            className={cn(
              "flex items-center gap-3",
              placeholderIndex % 2 !== 0 && "pl-5",
            )}
          >
            <SkeletonBlock className="size-4 border" />
            <SkeletonBlock className="h-2 w-28" />
          </div>
        ))}
      </section>
      <section className="admin-panel">
        <h2 className="text-base">Пищевая ценность (на 100 г)</h2>
        <div className="grid grid-cols-[repeat(auto-fit,minmax(120px,1fr))] gap-3">
          <FieldPlaceholders
            labels={["Вес (г)", "Ккал", "Белки", "Жиры", "Углеводы"]}
          />
        </div>
      </section>
      <section className="admin-panel">
        <h2 className="text-base">Фотографии</h2>
        <div className="grid grid-cols-3 gap-3">
          {[0, 1, 2].map((placeholderIndex) => (
            <SkeletonBlock
              key={placeholderIndex}
              className="aspect-square h-auto w-full rounded-xl"
            />
          ))}
        </div>
        <SkeletonLines count={1} />
      </section>
      <div className="flex flex-wrap gap-3">
        <ActionLink
          to="/admin/catalog"
          label={isEditing ? "Сохранить изменения" : "Создать товар"}
        />
        <ActionLink to="/admin/catalog" label="Отмена" variant="outline" />
      </div>
    </div>
  );
}
