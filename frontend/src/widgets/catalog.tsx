import { Link } from "react-router";
import { ArrowUpRight, ImageIcon } from "lucide-react";
import { Action, Lines, Block } from "@/shared/ui/wireframe";
export function Hero() {
  return (
    <section className="grid items-center overflow-hidden rounded-3xl bg-[#f4f2ef] md:grid-cols-[1.1fr_1fr]">
      <div className="p-5 sm:p-7 md:p-10 xl:p-14">
        <h1 className="mb-7 text-[clamp(2.1rem,4.6vw,4.8rem)] leading-[1.02] tracking-[-.055em]">
          Особенное
          <br />
          <em className="font-serif font-normal">в каждом слое.</em>
        </h1>
        <div className="flex flex-wrap gap-3">
          <Action to="/catalog" label="Смотреть каталог" />
          <Action to="/custom" label="Индивидуальный торт" outline />
        </div>
      </div>
      <svg viewBox="0 0 480 300" aria-hidden className="h-40 w-full md:h-auto">
        <ellipse cx="243" cy="252" rx="191" ry="15" fill="#dbd6d0" />
        {[0, 1, 2].map((i) => (
          <g key={i} transform={"translate(0 " + -i * 34 + ")"}>
            <path
              d="M92 177v40a148 38 0 0 0 296 0v-40"
              fill={["#9b9087", "#c7bdb2", "#a99d93"][i]}
            />
            <path d="M92 170v15a148 38 0 0 0 296 0v-15" fill="#fbfaf7" />
          </g>
        ))}
        <ellipse cx="240" cy="102" rx="148" ry="38" fill="#fffdf9" />
        <circle cx="238" cy="80" r="20" fill="#b85c55" />
        <path
          d="M238 65q3-35 33-46"
          stroke="#483e37"
          strokeWidth="3"
          fill="none"
          strokeLinecap="round"
        />
      </svg>
    </section>
  );
}
export function CatalogGrid({ home = false }: { home?: boolean }) {
  const Heading = home ? "h2" : "h1";
  return (
    <section className="stack min-w-0">
      <div className="flex items-center justify-between">
        <Heading className="text-3xl">Каталог</Heading>
        {home && (
          <Link className="flex gap-2 text-sm" to="/catalog">
            Смотреть всё
            <ArrowUpRight size={18} />
          </Link>
        )}
      </div>
      <div aria-hidden className="flex gap-3">
        {["w-16", "w-24", "w-20", "w-28"].map((width, i) => (
          <Block
            key={width}
            className={
              width + " h-9 rounded-full " + (i === 0 ? "bg-neutral-800" : "")
            }
          />
        ))}
      </div>
      <div className="grid grid-cols-2 gap-x-4 gap-y-8 md:grid-cols-3 lg:grid-cols-4 lg:gap-6">
        {Array.from({ length: home ? 4 : 12 }, (_, i) => (
          <Link
            key={i}
            aria-label={"Открыть товар " + (i + 1)}
            to={"/catalog/" + (i + 1)}
            className="group grid gap-4"
          >
            <div className="grid aspect-[5/4] place-items-center rounded-2xl bg-[#efefee] text-stone-400 group-hover:bg-stone-200">
              <ImageIcon size={34} strokeWidth={1.2} />
            </div>
            <Lines />
          </Link>
        ))}
      </div>
    </section>
  );
}
