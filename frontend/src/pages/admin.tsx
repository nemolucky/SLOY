import { Link } from "react-router";
import { Action, Block, Fields, Lines } from "@/shared/ui/wireframe";
import { Orders } from "./orders";
export function Dashboard() {
  return (
    <div className="stack">
      <h1>Обзор</h1>
      <div className="grid gap-4 md:grid-cols-3">
        {["Новые заказы", "В работе", "К выдаче"].map((label) => (
          <Link to="/admin/orders" className="panel" key={label}>
            {label}
            <Block className="h-8 w-14" />
          </Link>
        ))}
      </div>
      <Orders admin compact />
    </div>
  );
}
export function Products() {
  return (
    <div className="stack">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <h1>Товары</h1>
        <Action to="/admin/catalog/create" label="Создать товар" />
      </div>
      {[1, 2, 3, 4, 5].map((n) => (
        <Link
          className="flex items-center gap-4 border-b pb-4"
          key={n}
          to={"/admin/catalog/" + n + "/edit"}
        >
          <Block className="size-14" />
          <Lines />
          Изменить
        </Link>
      ))}
    </div>
  );
}
export function ProductForm({ edit = false }: { edit?: boolean }) {
  return (
    <div className="stack">
      <h1>{edit ? "Редактирование товара" : "Новый товар"}</h1>
      <div className="split">
        <section className="panel">
          <Fields
            labels={[
              "Название",
              "Категория",
              "Описание",
              "Цена",
              "Единица измерения",
              "КБЖУ на 100 г",
            ]}
          />
        </section>
        <section className="panel">
          <h2>Фотографии</h2>
          <Block className="h-48" />
          <Action to="/admin/catalog" label="К списку товаров" />
        </section>
      </div>
    </div>
  );
}
export function Categories() {
  return (
    <div className="stack">
      <h1>Категории</h1>
      <div className="split">
        <section className="panel">
          {[1, 2, 3].map((n) => (
            <div key={n} className="stack">
              <Lines />
              <Block className="ml-8 w-1/2" />
            </div>
          ))}
        </section>
        <section className="panel">
          <h2>Новая категория</h2>
          <Fields labels={["Название", "Родительская категория"]} />
        </section>
      </div>
    </div>
  );
}
export function Calendar() {
  return (
    <div className="stack">
      <h1>Календарь</h1>
      <Block className="h-7 w-40" />
      <div className="grid grid-cols-7 gap-1 text-center text-sm">
        {["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"].map((d) => (
          <span key={d}>{d}</span>
        ))}
        {Array.from({ length: 35 }, (_, i) => (
          <div
            key={i}
            className="grid h-16 gap-2 rounded-md border p-1 md:h-24 md:p-3"
          >
            {i < 31 && i + 1}
            {i % 4 === 0 && i < 31 && <Block />}
          </div>
        ))}
      </div>
    </div>
  );
}
export function Settings() {
  return (
    <div className="stack">
      <h1>Настройки</h1>
      <section className="panel">
        <Fields
          labels={[
            "Название кондитерской",
            "Контакты",
            "Адрес самовывоза",
            "Время работы",
          ]}
        />
      </section>
    </div>
  );
}
