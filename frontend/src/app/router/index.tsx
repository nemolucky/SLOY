import { createBrowserRouter, Outlet, ScrollRestoration } from "react-router";
import { AdminLayout, AuthLayout, MainLayout } from "@/app/layouts";
import { Cart, Custom, Home, Login, Product, Profile } from "@/pages/store";
import { Orders, Order } from "@/pages/orders";
import {
  Dashboard,
  Calendar,
  Categories,
  Products,
  ProductForm,
  Settings,
} from "@/pages/admin";
import { CatalogGrid } from "@/widgets/catalog";
import { Action } from "@/shared/ui/wireframe";
export const router = createBrowserRouter([
  {
    element: (
      <>
        <Outlet />
        <ScrollRestoration />
      </>
    ),
    children: [
      {
        path: "/",
        element: <MainLayout />,
        children: [
          { index: true, element: <Home /> },
          { path: "catalog", element: <CatalogGrid /> },
          { path: "catalog/:id", element: <Product /> },
          { path: "custom", element: <Custom /> },
          { path: "cart", element: <Cart /> },
          { path: "checkout", element: <Cart checkout /> },
          { path: "orders", element: <Orders /> },
          { path: "orders/:id", element: <Order /> },
          { path: "profile", element: <Profile /> },
          {
            path: "*",
            element: (
              <section className="stack items-start">
                <h1>404 · Страница не найдена</h1>
                <Action to="/" label="На главную" />
              </section>
            ),
          },
        ],
      },
      {
        path: "login",
        element: <AuthLayout />,
        children: [
          { index: true, element: <Login /> },
          { path: "verify", element: <Login verify /> },
        ],
      },
      {
        path: "admin",
        element: <AdminLayout />,
        children: [
          { index: true, element: <Dashboard /> },
          { path: "orders", element: <Orders admin /> },
          { path: "orders/:id", element: <Order admin /> },
          { path: "catalog", element: <Products /> },
          { path: "catalog/create", element: <ProductForm /> },
          { path: "catalog/:id/edit", element: <ProductForm edit /> },
          { path: "categories", element: <Categories /> },
          { path: "calendar", element: <Calendar /> },
          { path: "settings", element: <Settings /> },
        ],
      },
    ],
  },
]);
