# Nuri Backend

Go-бэкенд для мобильного приложения **Nuri** (аналог Candle для пар).

## Стек

- **Go 1.25** + `chi` (REST API и WebSocket `coder/websocket`)
- **PostgreSQL 17** + `pgx/v5` + `sqlc` + `goose` (миграции вшиты в бинарник)
- **Локальное хранилище медиа** (через интерфейс `media.Storage` — готово к переходу на S3/R2) + серверная обработка изображений (проверка MIME, автоповорот EXIF, удаление EXIF/GPS, превью для виджета) + HMAC-подписанные ссылки
- **Push-уведомления** через Firebase Cloud Messaging (iOS `mutable-content: 1` для NSE-виджета, Android high-priority data-only)

## Быстрый старт (локально)

1. Скопируйте переменные окружения:
   ```bash
   cp .env.example .env
   ```
2. Задайте `DATABASE_URL` и `MEDIA_SIGNING_KEY` в `.env`. Если `FIREBASE_CREDENTIALS` оставить пустым, push-уведомления будут логироваться без отправки в FCM.
3. Запустите сервер (при `AUTO_MIGRATE=true` миграции применяются автоматически):
   ```bash
   make run
   ```

## Запуск через Docker Compose (VPS)

```bash
cp .env.example .env
# заполните DOMAIN, PUBLIC_BASE_URL, POSTGRES_PASSWORD, MEDIA_SIGNING_KEY, FIREBASE_CREDENTIALS
make docker-up
```

## Полезные команды

- `make build` — собрать бинарник `bin/nuri-api`
- `make test` — запустить тесты
- `make sqlc` — перегенерировать код из `db/queries/*.sql`
- `make migrate-up` — применить миграции и завершить работу

## Основные эндпоинты (`/v1`)

| Метод | Путь | Описание |
|---|---|---|
| `POST` | `/v1/users` | Регистрация устройства без логина/пароля → `{token, user, invite_code}` |
| `GET` | `/v1/me` | Текущий профиль, состояние (`unpaired`/`waiting_approval`/`incoming_request`/`paired`), код |
| `PATCH` | `/v1/me` | Обновить имя / часовой пояс |
| `PUT` / `DELETE` | `/v1/me/avatar` | Загрузить / удалить аватар |
| `PUT` | `/v1/me/push-token` | Обновить FCM-токен |
| `DELETE` | `/v1/me` | Полное удаление аккаунта (при наличии пары — с разрывом связи) |
| `POST` | `/v1/invite-code/regenerate` | Выпустить новый 8-символьный код (отменяет входящий запрос) |
| `POST` | `/v1/pair-requests` | Отправить запрос на соединение по коду |
| `GET` | `/v1/pair-requests/current` | Текущий входящий/исходящий запрос |
| `POST` | `/v1/pair-requests/{id}/accept` | Принять запрос → создать пару (`started_on = null`, огонёк 0) |
| `POST` | `/v1/pair-requests/{id}/decline` | Отклонить запрос → сжечь старый код и выдать новый |
| `DELETE` | `/v1/pair-requests/{id}` | Отменить исходящий запрос (код владельца остаётся рабочим) |
| `GET` | `/v1/pair` | Полное состояние пары |
| `PATCH` | `/v1/pair` | Установить/сбросить дату начала отношений (`started_on`) |
| `DELETE` | `/v1/pair` | Разорвать связь (удаляются моменты, реакции, настроения и файлы) |
| `POST` | `/v1/moments` | Отправить момент (`photo`, `drawing`, `note`), заменяет предыдущий |
| `PUT` / `DELETE` | `/v1/moments/{id}/reaction` | Поставить / убрать реакцию на момент партнёра |
| `PUT` / `DELETE` | `/v1/mood` | Установить / очистить настроение |
| `GET` | `/v1/widget` | Облегчённый снимок для виджета на домашнем экране |
| `GET` | `/v1/ws` | WebSocket (токен в `Authorization: Bearer` или `?token=`) |
| `GET` | `/v1/media/*` | Отдача файлов по HMAC-подписанной ссылке |
| `GET` | `/v1/healthz` | Проверка живости сервера и БД |
| `GET` | `/privacy` / `/privacy-policy` | Политика конфиденциальности (`?lang=ru\|en\|kk`) |
