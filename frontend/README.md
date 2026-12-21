# слой. · Frontend

Адаптивный прототип на React 19, TypeScript, Vite, React Router 7, Tailwind CSS 4 и shadcn/ui (Base UI, Nova). Проверен на Node.js 24.

```sh
npm ci
npm run dev
```

- `npm run check` проверяет форматирование, ESLint и типы.
- `npm run build` собирает приложение в dist.
- `npm run preview` запускает локальный сервер собранного проекта.
- `npm run format` форматирует исходники.

## Навигация

- Магазин — / → /catalog → /catalog/:id → /cart → /checkout → /orders/:id. Дополнительно /custom, /orders и /profile.
- Вход — /login → /login/verify → /profile.
- Панель кондитера открывается из подвала магазина. В /admin доступны обзор, orders, orders/:id, catalog, catalog/create, catalog/:id/edit, categories, calendar и settings.
- Для прямых переходов при размещении на сервере направляйте неизвестные пути приложения на index.html.

## Устройство

В src/app лежат роутер, макеты и тема. Страницы собраны в pages, навигация и каталог в widgets. Общие элементы и статичные заглушки находятся в shared/ui. Алиасы для добавления компонентов через npx shadcn@latest add заданы в components.json. Слои features и entities можно добавить вместе с первыми сценариями и моделями данных.

Прототип показывает навигацию. Поля, карточки и суммы обозначены фигурами. Идентификаторы демонстрационные. Сервер, авторизация, проверка ролей, отправка сообщений и сохранение данных не подключены. Панель кондитера открыта для просмотра.
