import { createBrowserRouter, Outlet, ScrollRestoration } from "react-router";

import { AdminLayout } from "@/app/layouts/admin-layout";
import { AuthLayout } from "@/app/layouts/auth-layout";
import { MainLayout } from "@/app/layouts/main-layout";
import { HomePage } from "@/pages/home-page";
import { CatalogPage } from "@/pages/catalog-page";
import { ProductPage } from "@/pages/product-page";
import { CustomPage } from "@/pages/custom-page";
import { CartPage } from "@/pages/cart-page";
import { CheckoutPage } from "@/pages/checkout-page";
import { OrdersPage } from "@/pages/orders-page";
import { OrderPage } from "@/pages/order-page";
import { ProfilePage } from "@/pages/profile-page";
import { ProfileEditPage } from "@/pages/profile-edit-page";
import { LoginPage } from "@/pages/login-page";
import { VerifyPage } from "@/pages/verify-page";
import { AboutPage } from "@/pages/about-page";
import { GuaranteesPage } from "@/pages/guarantees-page";
import { NotFoundPage } from "@/pages/not-found-page";
import { AdminDashboardPage } from "@/pages/admin/dashboard-page";
import { AdminOrdersPage } from "@/pages/admin/orders-page";
import { AdminOrderPage } from "@/pages/admin/order-page";
import { AdminProductsPage } from "@/pages/admin/products-page";
import { AdminProductFormPage } from "@/pages/admin/product-form-page";
import { AdminCategoriesPage } from "@/pages/admin/categories-page";
import { AdminCalendarPage } from "@/pages/admin/calendar-page";
import { AdminSettingsPage } from "@/pages/admin/settings-page";

export const APP_ROUTER = createBrowserRouter([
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
          { index: true, element: <HomePage /> },
          { path: "catalog", element: <CatalogPage /> },
          { path: "catalog/:id", element: <ProductPage /> },
          { path: "custom", element: <CustomPage /> },
          { path: "cart", element: <CartPage /> },
          { path: "checkout", element: <CheckoutPage /> },
          { path: "orders", element: <OrdersPage /> },
          { path: "orders/:id", element: <OrderPage /> },
          { path: "profile", element: <ProfilePage /> },
          { path: "profile/edit", element: <ProfileEditPage /> },
          { path: "about", element: <AboutPage /> },
          { path: "guarantees", element: <GuaranteesPage /> },
          { path: "*", element: <NotFoundPage /> },
        ],
      },
      {
        path: "login",
        element: <AuthLayout />,
        children: [
          { index: true, element: <LoginPage /> },
          { path: "verify", element: <VerifyPage /> },
        ],
      },
      {
        path: "admin",
        element: <AdminLayout />,
        children: [
          { index: true, element: <AdminDashboardPage /> },
          { path: "orders", element: <AdminOrdersPage /> },
          { path: "orders/:id", element: <AdminOrderPage /> },
          { path: "catalog", element: <AdminProductsPage /> },
          { path: "catalog/create", element: <AdminProductFormPage /> },
          {
            path: "catalog/:id/edit",
            element: <AdminProductFormPage mode="edit" />,
          },
          { path: "categories", element: <AdminCategoriesPage /> },
          { path: "calendar", element: <AdminCalendarPage /> },
          { path: "settings", element: <AdminSettingsPage /> },
        ],
      },
    ],
  },
]);
