import { Menu } from "@base-ui/react/menu";
import { Check, Monitor, Moon, Sun } from "lucide-react";

import { useTheme } from "@/shared/lib/theme/use-theme";
import { Button } from "@/shared/ui/button";

const THEME_OPTIONS = [
  { value: "light", label: "Светлая", icon: Sun },
  { value: "dark", label: "Тёмная", icon: Moon },
  { value: "system", label: "Системная", icon: Monitor },
];

export function ThemeSwitcher() {
  const { theme, setTheme } = useTheme();
  const selectedOption = THEME_OPTIONS.find((option) => option.value === theme);
  const Icon = selectedOption?.icon ?? Monitor;

  return (
    <Menu.Root>
      <Menu.Trigger
        render={
          <Button
            variant="ghost"
            size="icon-sm"
            aria-label="Тема оформления"
            title={`Тема: ${selectedOption?.label}`}
          />
        }
      >
        <Icon aria-hidden="true" />
      </Menu.Trigger>
      <Menu.Portal>
        <Menu.Positioner align="end" sideOffset={8} className="z-50">
          <Menu.Popup className="w-44 rounded-xl border border-border bg-popover p-1 text-popover-foreground shadow-lg outline-none">
            <Menu.RadioGroup
              value={theme}
              onValueChange={setTheme}
              aria-label="Режим темы"
            >
              {THEME_OPTIONS.map(({ value, label, icon: OptionIcon }) => (
                <Menu.RadioItem
                  key={value}
                  value={value}
                  closeOnClick
                  className="flex min-h-10 cursor-pointer items-center gap-3 rounded-lg px-3 text-sm outline-none data-[highlighted]:bg-accent data-[highlighted]:text-accent-foreground"
                >
                  <OptionIcon size={16} aria-hidden="true" />
                  {label}
                  <Menu.RadioItemIndicator className="ml-auto">
                    <Check size={16} aria-hidden="true" />
                  </Menu.RadioItemIndicator>
                </Menu.RadioItem>
              ))}
            </Menu.RadioGroup>
          </Menu.Popup>
        </Menu.Positioner>
      </Menu.Portal>
    </Menu.Root>
  );
}
