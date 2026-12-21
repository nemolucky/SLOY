import { Link, useParams } from "react-router";
import { Hero, CatalogGrid } from "@/widgets/catalog";
import { Action, Block, Lines, Fields } from "@/shared/ui/wireframe";
import { Separator } from "@/shared/ui/separator";
export function Home() {
  return (
    <div className="grid grid-cols-1 gap-10">
      <Hero />
      <CatalogGrid home />
    </div>
  );
}
export function Product() {
  return (
    <div className="stack">
      <Link to="/catalog">← Каталог</Link>
      <div className="split">
        <div className="stack">
          <Block className="aspect-[4/3] h-auto" />
          <div className="flex gap-3">
            {[1, 2, 3].map((n) => (
              <Block key={n} className="size-16" />
            ))}
          </div>
        </div>
        <section className="panel">
          <h1>Десерт №{useParams().id}</h1>
          <Lines />
          <Fields labels={["Размер", "Количество"]} />
          <Action to="/cart" label="Перейти в корзину" />
          <Separator />
          <h2>Состав и КБЖУ</h2>
          <Lines />
        </section>
      </div>
    </div>
  );
}
export function Custom() {
  return (
    <div className="stack">
      <h1>Индивидуальный торт</h1>
      <div className="split">
        <section className="panel">
          <Fields
            labels={[
              "Количество гостей",
              "Желаемая дата",
              "Бюджет",
              "Пожелания",
            ]}
          />
          <Action to="/orders/101" label="К обсуждению заказа" />
        </section>
        <section className="panel">
          <h2>Пример оформления</h2>
          <Block className="h-64" />
        </section>
      </div>
    </div>
  );
}
export function Items() {
  return (
    <section className="panel">
      <h2>Состав заказа</h2>
      {[1, 2].map((n) => (
        <Link
          aria-label={"Товар " + n}
          to={"/catalog/" + n}
          key={n}
          className="flex items-center gap-4"
        >
          <Block className="size-16" />
          <Lines />
          <Block className="w-12" />
        </Link>
      ))}
      <Separator />
      <div className="flex items-center justify-between">
        Итого
        <Block className="w-20" />
      </div>
    </section>
  );
}
export function Cart({ checkout = false }: { checkout?: boolean }) {
  return (
    <div className="stack">
      <h1>{checkout ? "Оформление заказа" : "Корзина"}</h1>
      <div className="split">
        <Items />
        <section className="panel">
          {checkout ? (
            <>
              <Fields
                labels={["Контакты", "Способ получения", "Комментарий"]}
              />
              <Action to="/orders/101" label="К чату по заказу" />
            </>
          ) : (
            <>
              <h2>Ваш заказ</h2>
              <Lines />
              <Action to="/checkout" label="Перейти к оформлению" />
              <Action to="/catalog" label="Продолжить покупки" outline />
            </>
          )}
        </section>
      </div>
    </div>
  );
}
export function Profile() {
  return (
    <div className="stack">
      <h1>Профиль</h1>
      <div className="split">
        <section className="panel">
          <Block className="size-20 rounded-full" />
          <Fields labels={["Имя", "Телефон", "Email"]} />
        </section>
        <section className="panel">
          <Action to="/orders" label="Мои заказы" />
          <Action to="/login" label="Войти" outline />
        </section>
      </div>
    </div>
  );
}
export function Login({ verify = false }: { verify?: boolean }) {
  return (
    <section className="panel">
      <h1>{verify ? "Код из письма" : "Вход"}</h1>
      {verify ? (
        <div className="flex gap-2">
          {Array.from({ length: 6 }, (_, i) => (
            <Block key={i} className="h-12 flex-1" />
          ))}
        </div>
      ) : (
        <Fields labels={["Email"]} />
      )}
      <Action
        to={verify ? "/profile" : "/login/verify"}
        label={verify ? "Перейти в профиль" : "Продолжить"}
      />
      {verify && <Link to="/login">Изменить email</Link>}
    </section>
  );
}
