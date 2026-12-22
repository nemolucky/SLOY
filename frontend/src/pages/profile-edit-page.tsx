import { ActionLink } from "@/shared/ui/action-link";
import { FieldPlaceholders } from "@/shared/ui/wireframe";

export function ProfileEditPage() {
  return (
    <div className="narrow page pt-9">
      <h1 className="mb-7">Редактирование профиля</h1>
      <div className="stack max-w-130 gap-4">
        <FieldPlaceholders
          labels={[
            "Электронная почта (подтверждена)",
            "Имя *",
            "Фамилия *",
            "Отчество",
            "Телефон",
            "Telegram",
          ]}
        />
        <div className="mt-2 flex flex-wrap gap-3">
          <ActionLink to="/profile" label="Сохранить" />
          <ActionLink to="/profile" label="Отмена" variant="outline" />
        </div>
      </div>
    </div>
  );
}
