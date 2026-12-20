ALTER TABLE clients
    ADD COLUMN phone text NOT NULL DEFAULT '' CHECK (char_length(phone) <= 50),
    ADD COLUMN email text NOT NULL DEFAULT '' CHECK (char_length(email) <= 254);

-- Переносим только строки с одним номером или одним адресом. Остальной текст остаётся в contacts.
UPDATE clients SET phone = btrim(contacts), contacts = ''
WHERE btrim(contacts) ~ '^\+?[0-9(). -]+$'
    AND char_length(btrim(contacts)) <= 50
    AND char_length(regexp_replace(contacts, '[^0-9]', '', 'g')) BETWEEN 7 AND 15;

UPDATE clients SET email = btrim(contacts), contacts = ''
WHERE char_length(btrim(contacts)) <= 254
    AND btrim(contacts) ~ '^[A-Za-z0-9_%+-]+(\.[A-Za-z0-9_%+-]+)*@[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$';
