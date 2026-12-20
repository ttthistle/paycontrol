ALTER TABLE clients
    ADD COLUMN notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 2000);

ALTER TABLE obligations
    ADD COLUMN notes text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 2000);
