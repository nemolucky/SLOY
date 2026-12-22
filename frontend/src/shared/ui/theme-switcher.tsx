import { AnimateIcon } from "@animate-ui/react/icons";
import { AnimatePresence, motion, useReducedMotion } from "motion/react";

import { useTheme } from "@/shared/lib/theme/use-theme";
import { Sun } from "@/shared/ui/animated-icons/sun";
import { Moon } from "@/shared/ui/animated-icons/moon";
import { Button } from "@/shared/ui/button";

export function ThemeSwitcher() {
  const { resolvedTheme, setTheme } = useTheme();
  const shouldReduceMotion = useReducedMotion();
  const isDark = resolvedTheme === "dark";
  const label = isDark ? "Включить светлую тему" : "Включить тёмную тему";

  return (
    <AnimateIcon animateOnHover animateOnTap speed={2} asChild>
      <Button
        variant="ghost"
        size="icon"
        className="rounded-full"
        aria-label={label}
        title={label}
        onClick={() => setTheme(isDark ? "light" : "dark")}
      >
        <AnimatePresence initial={false} mode="wait">
          <motion.span
            key={resolvedTheme}
            className="inline-flex"
            initial={shouldReduceMotion ? false : { opacity: 0, rotate: -8 }}
            animate={{ opacity: 1, rotate: 0 }}
            exit={shouldReduceMotion ? undefined : { opacity: 0, rotate: 8 }}
            transition={{ duration: shouldReduceMotion ? 0 : 0.14 }}
          >
            {isDark ? (
              <Sun
                size={24}
                strokeWidth={1.6}
                className="size-6"
                aria-hidden="true"
              />
            ) : (
              <Moon
                size={24}
                strokeWidth={1.6}
                className="size-6"
                aria-hidden="true"
              />
            )}
          </motion.span>
        </AnimatePresence>
      </Button>
    </AnimateIcon>
  );
}
