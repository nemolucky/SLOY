import { CatalogSection } from "@/widgets/catalog-section";

import { HomeHero } from "./home-hero";
import { CustomCakePromo } from "./custom-cake-promo";

export function HomePage() {
  return (
    <>
      <HomeHero />
      <CatalogSection />
      <CustomCakePromo />
    </>
  );
}
