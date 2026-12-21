import { Link, useParams } from "react-router";
import { ChevronRight } from "lucide-react";
import { Block, Fields, Lines } from "@/shared/ui/wireframe";
import { Items } from "./store";
export function Orders({
  admin = false,
  compact = false,
}: {
  admin?: boolean;
  compact?: boolean;
}) {
  const Heading = compact ? "h2" : "h1";
  return (
    <section className="stack">
      <Heading>
        {compact ? "Последние заказы" : admin ? "Заказы" : "Мои заказы"}
      </Heading>
      <div className="divide-y rounded-2xl border">
        {[101, 102, 103, 104, 105].slice(0, compact ? 3 : 5).map((id) => (
          <Link
            key={id}
            className="flex items-center gap-4 p-5 hover:bg-accent"
            to={(admin ? "/admin" : "") + "/orders/" + id}
          >
            №{id}
            <Lines />
            <Block className="h-6 w-16 rounded-full md:w-28" />
            <ChevronRight size={18} />
          </Link>
        ))}
      </div>
    </section>
  );
}
export function Order({ admin = false }: { admin?: boolean }) {
  return (
    <div className="stack">
      <Link to={admin ? "/admin/orders" : "/orders"}>← К заказам</Link>
      <h1>Заказ №{useParams().id}</h1>
      <div className="split">
        <div className="stack">
          <Items />
          <section className="panel">
            {admin ? (
              <Fields labels={["Статус", "Дата готовности", "Стоимость"]} />
            ) : (
              <>
                <h2>Статус заказа</h2>
                <Lines />
              </>
            )}
          </section>
        </div>
        <section className="panel">
          <h2>Чат по заказу</h2>
          {[1, 2, 3, 4].map((n) => (
            <Block
              key={n}
              className={
                n % 2 ? "h-14 w-3/4" : "h-20 w-2/3 self-end bg-stone-300"
              }
            />
          ))}
          <Fields labels={["Сообщение"]} />
        </section>
      </div>
    </div>
  );
}
