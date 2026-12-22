import { AnimateIcon } from "@animate-ui/react/icons";
import { useState, type KeyboardEvent } from "react";
import { Link } from "react-router";
import { ArrowLeft } from "@/shared/ui/animated-icons/arrow-left";

import { SkeletonBlock } from "@/shared/ui/wireframe";
import { cn } from "@/shared/lib/utils";
import { OrderChat } from "@/widgets/order-chat";
import { OrderDetails } from "@/widgets/order-details";

type OrderTab = "order" | "chat";

interface OrderWorkspaceProps {
  orderId?: string;
  view?: "customer" | "admin";
}

const ORDER_TABS: { value: OrderTab; label: string }[] = [
  { value: "order", label: "Заказ" },
  { value: "chat", label: "Переписка" },
];

export function OrderWorkspace({
  orderId,
  view = "customer",
}: OrderWorkspaceProps) {
  const [activeTab, setActiveTab] = useState<OrderTab>("order");
  const isAdmin = view === "admin";

  function handleTabKeyDown(
    event: KeyboardEvent<HTMLButtonElement>,
    currentTab: OrderTab,
  ) {
    let nextTab: OrderTab;

    switch (event.key) {
      case "Home":
        nextTab = "order";
        break;
      case "End":
        nextTab = "chat";
        break;
      case "ArrowLeft":
      case "ArrowRight":
        nextTab = currentTab === "order" ? "chat" : "order";
        break;
      default:
        return;
    }

    event.preventDefault();
    setActiveTab(nextTab);
    document.getElementById(`tab-${nextTab}`)?.focus();
  }

  return (
    <div className={cn("min-w-0", !isAdmin && "pt-5")}>
      <div className="mb-4 flex items-center justify-between gap-4">
        <AnimateIcon animateOnHover animateOnTap asChild>
          <Link
            to={isAdmin ? "/admin/orders" : "/orders"}
            className="flex min-h-11 items-center gap-2 text-sm"
          >
            <ArrowLeft size={16} />
            {isAdmin ? "Все заказы" : "Мои заказы"}
          </Link>
        </AnimateIcon>
        <SkeletonBlock className="h-6 w-28 rounded-full" />
      </div>
      <div
        role="tablist"
        aria-label="Раздел заказа"
        className="mb-4 flex border-b tablet:hidden"
      >
        {ORDER_TABS.map(({ value, label }) => (
          <button
            key={value}
            type="button"
            role="tab"
            id={`tab-${value}`}
            aria-selected={activeTab === value}
            aria-controls={`order-${value}`}
            tabIndex={activeTab === value ? 0 : -1}
            onKeyDown={(event) => handleTabKeyDown(event, value)}
            onClick={() => setActiveTab(value)}
            className="min-h-12 flex-1 border-b-2 border-transparent py-3 text-sm text-muted-foreground aria-selected:border-primary aria-selected:text-primary"
          >
            {label}
          </button>
        ))}
      </div>
      <div
        className={cn(
          "grid min-w-0 items-start gap-6 tablet:grid-cols-[340px_minmax(0,1fr)] wide:grid-cols-[420px_minmax(0,1fr)]",
          !isAdmin && "pt-2 pb-12",
        )}
      >
        <OrderDetails
          orderId={orderId}
          view={view}
          className={cn(activeTab !== "order" && "hidden")}
        />
        <OrderChat
          view={view}
          className={cn(activeTab !== "chat" && "hidden tablet:flex")}
        />
      </div>
    </div>
  );
}
