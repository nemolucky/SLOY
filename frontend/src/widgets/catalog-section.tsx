import { Link } from "react-router";
import { ChevronDown, Search } from "lucide-react";

import { ActionLink } from "@/shared/ui/action-link";
import {
  SkeletonLines,
  SkeletonBlock,
  FilterChipsPlaceholder,
} from "@/shared/ui/wireframe";
import { cn } from "@/shared/lib/utils";

interface CatalogSectionProps {
  headingLevel?: "h1" | "h2";
}

interface CatalogProductCardProps {
  productNumber: number;
  descriptionSize: "short" | "long";
}

export function CatalogSection({
  headingLevel: Heading = "h2",
}: CatalogSectionProps) {
  return (
    <section id="catalog" className="min-w-0 pt-6 pb-18">
      <div className="mb-6 flex flex-wrap items-end justify-between gap-5">
        <Heading className="font-serif text-[clamp(40px,5vw,68px)] leading-none tracking-[-.03em]">
          Каталог
        </Heading>
        <div
          aria-hidden="true"
          className="flex w-full flex-wrap gap-2 mobile:w-auto mobile:gap-3"
        >
          <div className="flex h-11.5 w-full items-center gap-3 rounded-input border bg-surface px-4 mobile:w-60">
            <Search size={18} className="text-muted-foreground" />
            <SkeletonBlock className="w-2/3" />
          </div>
          <div className="flex h-11.5 w-full items-center justify-between rounded-input border bg-surface px-4 mobile:w-47.5">
            <SkeletonBlock className="w-2/3" />
            <ChevronDown size={16} />
          </div>
        </div>
      </div>
      <FilterChipsPlaceholder />
      <div className="mt-7 grid grid-cols-2 gap-3 mobile:gap-4.5 tablet:grid-cols-3 wide:grid-cols-4">
        {Array.from({ length: 8 }, (_, index) => (
          <CatalogProductCard
            key={index}
            productNumber={index + 1}
            descriptionSize={index === 2 || index === 3 ? "short" : "long"}
          />
        ))}
      </div>
    </section>
  );
}

function CatalogProductCard({
  productNumber,
  descriptionSize,
}: CatalogProductCardProps) {
  return (
    <article className="flex min-w-0 flex-col overflow-hidden rounded-[18px] border border-transparent bg-surface">
      <Link
        to={"/catalog/" + productNumber}
        aria-label={"Открыть товар " + productNumber}
      >
        <SkeletonBlock className="aspect-[4/4.2] h-auto w-full rounded-none" />
      </Link>
      <div className="flex flex-1 flex-col gap-2 p-2.5 mobile:p-4">
        <Link
          to={"/catalog/" + productNumber}
          aria-label={"Описание товара " + productNumber}
          className="flex min-w-0 items-start gap-2"
        >
          <SkeletonLines
            className={cn(
              "items-center gap-1 tablet:h-[25px] tablet:gap-0",
              descriptionSize === "short" ? "h-[41px]" : "h-[61px]",
            )}
          />
          <SkeletonBlock className="h-3 w-1/4" />
        </Link>
        <SkeletonBlock className="mt-1 h-2 w-2/5" />
        <ActionLink
          to="/cart"
          label="В корзину"
          className="mt-2 min-h-9 w-full rounded-[10px] px-2 py-1.5 text-[13px]"
        />
      </div>
    </article>
  );
}
