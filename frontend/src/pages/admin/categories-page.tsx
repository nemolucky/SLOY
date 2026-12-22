import { AnimateIcon } from "@animate-ui/react/icons";
import { useState } from "react";
import { Plus } from "@/shared/ui/animated-icons/plus";

import { CategoryTree } from "./category-tree";
import { CategoryEditorDialog } from "./category-editor-dialog";

export function AdminCategoriesPage() {
  const [editorMode, setEditorMode] = useState<"create" | "edit" | null>(null);

  return (
    <div className="stack max-w-190 gap-6">
      <div className="page-heading">
        <h1>Категории</h1>
        <AnimateIcon animateOnHover animateOnTap asChild>
          <button
            type="button"
            onClick={() => setEditorMode("create")}
            className="flex min-h-11 items-center gap-2 rounded-button bg-primary px-4 py-2 text-sm text-primary-foreground"
          >
            <Plus size={16} />
            Добавить категорию
          </button>
        </AnimateIcon>
      </div>
      <CategoryTree
        onCreate={() => setEditorMode("create")}
        onEdit={() => setEditorMode("edit")}
      />
      <CategoryEditorDialog
        mode={editorMode}
        onClose={() => setEditorMode(null)}
      />
    </div>
  );
}
