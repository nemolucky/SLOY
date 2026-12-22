import { Dialog } from "@base-ui/react/dialog";

import { FieldPlaceholders } from "@/shared/ui/wireframe";

interface CategoryEditorDialogProps {
  mode: "create" | "edit" | null;
  onClose: () => void;
}

export function CategoryEditorDialog({
  mode,
  onClose,
}: CategoryEditorDialogProps) {
  function handleOpenChange(isOpen: boolean) {
    if (!isOpen) onClose();
  }
  return (
    <Dialog.Root open={mode !== null} onOpenChange={handleOpenChange}>
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-50 bg-overlay/40" />
        <Dialog.Popup className="fixed top-1/2 left-1/2 z-50 grid max-h-[calc(100dvh-32px)] w-[calc(100%-32px)] max-w-105 -translate-x-1/2 -translate-y-1/2 gap-5 overflow-y-auto rounded-card border bg-card p-6">
          <Dialog.Title className="text-lg">
            {mode === "edit" ? "Редактировать категорию" : "Новая категория"}
          </Dialog.Title>
          <Dialog.Description className="sr-only">
            Поля категории в прототипе
          </Dialog.Description>
          <FieldPlaceholders
            labels={["Название *", "Родительская категория"]}
          />
          <div className="flex flex-wrap justify-end gap-3">
            <Dialog.Close className="min-h-11 rounded-button border px-4 text-sm">
              Отмена
            </Dialog.Close>
            <Dialog.Close className="min-h-11 rounded-button bg-primary px-4 text-sm text-primary-foreground">
              Сохранить
            </Dialog.Close>
          </div>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
