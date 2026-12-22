import { ActionLink } from "@/shared/ui/action-link";
import { FieldPlaceholder, FieldPlaceholders } from "@/shared/ui/wireframe";

export function AdminSettingsPage() {
  return (
    <div className="stack max-w-190 gap-8">
      <h1>Настройки</h1>
      <section className="admin-panel">
        <h2>О кондитерской</h2>
        <FieldPlaceholder label="Название кондитерской" />
        <FieldPlaceholder label="Описание" multiline />
      </section>
      <section className="admin-panel">
        <h2>Контакты и получение</h2>
        <FieldPlaceholders
          labels={[
            "Электронная почта",
            "Телефон",
            "Адрес самовывоза",
            "Время работы",
          ]}
        />
      </section>
      <ActionLink
        to="/admin"
        label="Сохранить настройки"
        className="self-start"
      />
    </div>
  );
}
