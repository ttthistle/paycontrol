-- При удалении заказа PostgreSQL удаляет его оплаты и напоминания в том же запросе.
ALTER TABLE payments
    DROP CONSTRAINT payments_obligation_id_fkey,
    ADD CONSTRAINT payments_obligation_id_fkey
        FOREIGN KEY (obligation_id) REFERENCES obligations(id) ON DELETE CASCADE;

ALTER TABLE reminders
    DROP CONSTRAINT reminders_obligation_id_fkey,
    ADD CONSTRAINT reminders_obligation_id_fkey
        FOREIGN KEY (obligation_id) REFERENCES obligations(id) ON DELETE CASCADE;
