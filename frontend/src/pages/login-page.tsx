import { Logo } from "@/shared/ui/logo";
import { ActionLink } from "@/shared/ui/action-link";
import { FieldPlaceholder, SkeletonLines } from "@/shared/ui/wireframe";

export function LoginPage() {
  return (
    <section className="stack gap-6 rounded-card border px-8 py-9">
      <div className="stack gap-2">
        <Logo />
        <h1 className="section-heading mt-2">Войти в аккаунт</h1>
        <SkeletonLines count={3} className="h-[60px] items-center" />
      </div>
      <FieldPlaceholder label="Электронная почта" />
      <ActionLink to="/login/verify" label="Получить код" />
    </section>
  );
}
