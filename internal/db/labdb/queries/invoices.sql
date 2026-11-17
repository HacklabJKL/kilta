-- name: CreateInvoice :one
INSERT INTO invoice (member_id, issued_on, due_on, note) VALUES (?, ?, ?, ?) RETURNING id;

-- name: SetInvoiceReference :exec
UPDATE invoice SET reference = ? WHERE id = ?;

-- name: InvoiceByReference :one
SELECT * FROM invoice WHERE reference = ?;

-- name: InvoicesOfMember :many
-- Each invoice with what it was for (its receivable debits). What is still
-- open depends on which payments settle it, which labdb.MemberAccount works
-- out.
SELECT i.id, i.member_id, i.issued_on, i.due_on, i.reference,
       CAST(COALESCE(SUM(l.debit_cents), 0) AS CENTS_INTEGER) AS total_cents
FROM invoice i LEFT JOIN journal_line l ON l.invoice_id = i.id
WHERE i.member_id = ?
GROUP BY i.id
ORDER BY i.issued_on, i.id;

-- name: OpenOnInvoice :one
-- Debits minus credits made on the invoice itself, before any other credit
-- of the member's is allocated to it.
SELECT CAST(COALESCE(SUM(debit_cents) - SUM(credit_cents), 0) AS CENTS_INTEGER) AS open_cents
FROM journal_line WHERE invoice_id = ?;
