-- A past payment is linked to the stored bank row for the same money by its
-- booking day or, failing that, its value date (finance.LinkPastPayments).

-- +goose Up
CREATE INDEX bank_transaction_value ON bank_transaction (value_date, amount_cents) WHERE value_date IS NOT NULL;

-- +goose Down
-- A lab's database is never migrated down; restore from a backup instead.
SELECT 1;
