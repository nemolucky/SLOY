import { ActionLink } from "@/shared/ui/action-link";

export function NotFoundPage() {
  return (
    <section className="page stack items-start">
      <h1>Страница не найдена</h1>
      <ActionLink to="/" label="На главную" />
    </section>
  );
}
