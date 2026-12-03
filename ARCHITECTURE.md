# Архитектура PayControl

Для текущей версии достаточно одного Go-процесса и PostgreSQL. Обработчики HTTP и фоновая задача используют общий пул соединений с БД. Для демонстрации роль клиента выполняет PowerShell. React сможет вызывать те же маршруты.

```mermaid
flowchart LR
    Client[Клиент API] -->|HTTP и cookie| API[Go REST API]
    API -->|database/sql и pgx| DB[(PostgreSQL)]
    Worker[Фоновая задача Go] -->|Ищет события и пишет журнал| DB
    Worker -->|Режим smtp| Mail[Почтовый сервер]
    Worker -->|Режим log| Log[Журнал демо]
    subgraph App[Процесс PayControl]
        API
        Worker
    end
```

## Схема базы

```mermaid
erDiagram
    USERS ||--o{ SESSIONS : "открывает"
    USERS ||--o{ CLIENTS : "добавляет"
    USERS ||--o{ OBLIGATIONS : "отслеживает"
    CLIENTS ||--o{ OBLIGATIONS : "связаны"
    OBLIGATIONS ||--o{ PAYMENTS : "погашаются"
    OBLIGATIONS ||--o{ REMINDERS : "создают события"
    USERS {
        bigint id PK
        text email UK
        text password_hash
        boolean reminders_enabled
        timestamptz created_at
    }
    SESSIONS {
        bytea token_hash PK
        bigint user_id FK
        timestamptz expires_at
    }
    CLIENTS {
        bigint id PK
        bigint user_id FK
        text name
        text contacts
        timestamptz archived_at
    }
    OBLIGATIONS {
        bigint id PK
        bigint user_id FK
        bigint client_id FK
        text title
        bigint amount_minor
        date due_date
        text currency
        timestamptz archived_at
    }
    PAYMENTS {
        bigint id PK
        bigint obligation_id FK
        bigint amount_minor
        timestamptz paid_at
        text idempotency_key
    }
    REMINDERS {
        bigint id PK
        bigint obligation_id FK
        date due_date
        text type
        timestamptz scheduled_at
        timestamptz next_attempt_at
        text status
        text delivery_mode
        int attempts
        timestamptz claimed_at
        timestamptz sent_at
    }
```

## Как проходит запрос на оплату

1. Go проверяет сессию из cookie и читает ID её владельца из БД.
2. Запрос блокирует строку обязательства на время транзакции. Запись должна принадлежать владельцу сессии.
3. После блокировки Go читает сумму всех поступлений. Если нового платежа больше, чем остаток, API возвращает `409`.
4. Если всё в порядке, поступление записывается. Следующий запрос к карточке или панели сразу учитывает его.

Ключ пользователя и клиента связан составным внешним ключом. Это сохраняет принадлежность клиента владельцу обязательства и на уровне PostgreSQL. При расчёте статуса используется календарная дата из `APP_TIMEZONE`, а фактическое время платежа хранится с часовым поясом.

## Как планируется напоминание

Фоновая задача находит непогашенные обязательства с подходящим сроком. Сочетание ID обязательства, даты срока и типа события уникально. Перед отправкой воркер резервирует запись и повторно проверяет остаток и настройки аккаунта. Результат отражается в журнале. При неопределённом результате SMTP выбирается статус `uncertain`, чтобы очередной проход планировщика не продублировал письмо.
