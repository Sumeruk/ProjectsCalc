# Project & Budget HTTP Service

HTTP-сервис на Go для управления проектами, этапами, ресурсами и бюджетом.

## Реализовано:

- Go Standard Project Layout: `cmd/`, `internal/`, `api/`, `scripts/`.
- 14 HTTP-эндпоинтов
- Единый JSON-формат ответа: `data`, `error`, `meta`.
- DI через интерфейсы, интерфейсы объявлены на стороне потребителя в `internal/service`.
- Кастомные доменные типы: `ProjectID`, `UserID`, `ProjectStatus`, `AccessRole`, `Date`.
- PostgreSQL через `database/sql`, параметризованные запросы без SQL-инъекций.
- Настройка пула соединений: `DB_MAX_OPEN_CONNS`, `DB_MAX_IDLE_CONNS`, `DB_CONN_MAX_LIFETIME`.
- Собственные типы ошибок в доменном слое.
- Graceful shutdown: сначала останавливается HTTP-сервер, затем фоновые воркеры, затем закрывается БД.
- Асинхронный пересчет бюджета через `errgroup` и `channels`.
- Unit-тесты сервиса с gomock-style моками.

## Запуск

1. Создать базу PostgreSQL и применить схему:

```powershell
psql "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable" -f .\scripts\schema.sql
```

2. Задать переменные окружения:

```powershell
$env:HTTP_ADDR=":8080"
$env:DATABASE_URL="postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"
```

3. Запусить сервис:

```powershell
make run
```

Если `make` недоступен:

```powershell
go run ./cmd/http-service
```

## Тесты и покрытие

```powershell
make test
make cover
```

Обновление моков:

```powershell
go install go.uber.org/mock/mockgen@v0.5.0
make mock
```

## Авторизация

Для авторизации используется Bearer-токен

Пример токена:

```text
Authorization: Bearer 11111111-1111-1111-1111-111111111111
```

Пользователь без роли по проекту не видит проект. `reader` может только читать, `editor` может менять проект, `owner` может управлять доступом и удалять проект.

## Примеры запросов

Создать проект:

```powershell
curl -Method POST http://localhost:8080/api/v1/projects `
  -Headers @{Authorization="Bearer 11111111-1111-1111-1111-111111111111"} `
  -ContentType "application/json" `
  -Body '{"name":"ERP rollout","description":"Internal automation"}'
```

Получить список проектов:

```powershell
curl -Method GET http://localhost:8080/api/v1/projects `
  -Headers @{Authorization="Bearer 11111111-1111-1111-1111-111111111111"}
```

Справочник людей:

```powershell
curl -Method GET http://localhost:8080/api/v1/resources `
  -Headers @{Authorization="Bearer 11111111-1111-1111-1111-111111111111"}
```

Добавить этап:

```powershell
curl -Method POST http://localhost:8080/api/v1/projects/<project_id>/stages `
  -Headers @{Authorization="Bearer 11111111-1111-1111-1111-111111111111"} `
  -ContentType "application/json" `
  -Body '{"name":"Discovery","start_date":"2026-02-01","end_date":"2026-02-10"}'
```

Добавить ресурс на проект:

```powershell
curl -Method POST http://localhost:8080/api/v1/projects/<project_id>/resources `
  -Headers @{Authorization="Bearer 11111111-1111-1111-1111-111111111111"} `
  -ContentType "application/json" `
  -Body '{"resource_id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","workload_percentage":75}'
```

Выдать доступ читателю:

```powershell
curl -Method POST http://localhost:8080/api/v1/projects/<project_id>/access `
  -Headers @{Authorization="Bearer 11111111-1111-1111-1111-111111111111"} `
  -ContentType "application/json" `
  -Body '{"user_id":"22222222-2222-2222-2222-222222222222","role":"reader"}'
```
