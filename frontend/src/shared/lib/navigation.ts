export function isShopRouteActive(pathname: string, to: string) {
  return (
    pathname === to ||
    pathname.startsWith(to + "/") ||
    (to === "/catalog" && pathname === "/") ||
    (to === "/cart" && pathname === "/checkout")
  );
}
