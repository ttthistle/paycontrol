# Архитектура PayControl

Интерфейс PayControl работает в браузере и обращается к Go API. HTTP-обработчики принимают запросы, сервис проверяет правила, а слой `postgres` работает с базой. Планировщик напоминаний использует тот же слой хранения.

```mermaid
flowchart LR
    subgraph App[Процесс PayControl]
        API[HTTP-обработчики] --> Service[Сервис]
        Service --> Store[Слой PostgreSQL]
        Worker[Планировщик напоминаний] --> Store
        Worker --> Mailer[Отправка писем]
    end
    Browser[Интерфейс React] -->|HTTP и cookie| API
    Store -->|SQL| DB[(PostgreSQL)]
    Mailer -->|Режим smtp| Mail[Почтовый сервер]
```

В [`main.go`](main.go) создаются подключение к базе, сервис, HTTP-сервер и планировщик. Если задана папка `WEB_DIR`, Go также отдаёт собранный интерфейс.

Во [фронтенде](frontend/README.md) страницы и формы сгруппированы по разделам. Общие компоненты таблиц и форм хранятся в `components`, а запросы к API и форматирование данных — в `shared`.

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
        text display_name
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
        text phone
        text email
        text notes
        timestamptz archived_at
    }
    OBLIGATIONS {
        bigint id PK
        bigint user_id FK
        bigint client_id FK
        text title
        text notes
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

1. [HTTP-обработчик](internal/httpapi/payments.go) читает сумму из запроса и передаёт её в сервис вместе с ID пользователя из сессии.
2. [Сервис оплат](internal/service/payments.go) открывает транзакцию. [Слой PostgreSQL](internal/postgres/obligations.go) блокирует строку обязательства и читает сумму уже сохранённых оплат. Если в это время приходит другой запрос, он ждёт освобождения строки.
3. Сервис вычисляет остаток. Если новая оплата больше остатка, HTTP-слой возвращает `409`. Если проверка прошла, [слой PostgreSQL](internal/postgres/payments.go) записывает поступление и завершает транзакцию.
4. Следующий запрос к карточке или сводке учитывает новое поступление.

PostgreSQL проверяет, что клиент и обязательство принадлежат одному пользователю. Статус оплаты зависит от календарной даты в часовом поясе `APP_TIMEZONE`. Время поступления хранится с часовым поясом.

## Как планируется напоминание

Фоновая задача находит непогашенные обязательства с подходящим сроком. Сочетание ID обязательства, даты срока и типа события уникально. Перед отправкой воркер резервирует запись и повторно проверяет остаток и настройки аккаунта. Результат отражается в журнале. При неопределённом результате SMTP выбирается статус `uncertain`, чтобы очередной проход планировщика не продублировал письмо.
