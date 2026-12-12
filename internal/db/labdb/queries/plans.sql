-- The lab's plans: what it charges for, at what price, granting what. See
-- labdb/plans.go.

-- name: ListPlans :many
-- Every plan, with how many members hold it today.
SELECT p.*,
       CAST((SELECT COUNT(DISTINCT s.member_id) FROM subscription s
             WHERE s.plan_id = p.id AND s.starts_on <= @today
               AND (s.ends_on IS NULL OR s.ends_on >= @today)) AS INTEGER) AS subscribers
FROM plan p
ORDER BY p.archived, COALESCE(p.exclusive_group, '~'), p.name;

-- name: GetPlan :one
SELECT * FROM plan WHERE id = ?;

-- name: PlanByName :one
SELECT * FROM plan WHERE name = ?;

-- name: CreatePlan :one
INSERT INTO plan (name, every_months, income_account_id, invoiced, exclusive_group)
VALUES (?, ?, ?, ?, ?)
RETURNING id;

-- name: UpdatePlan :exec
-- Everything but every_months, which is fixed.
UPDATE plan SET name = ?, income_account_id = ?, invoiced = ?, exclusive_group = ?, archived = ?
WHERE id = ?;

-- name: PricesOfPlan :many
SELECT * FROM plan_price WHERE plan_id = ? ORDER BY effective_from;

-- name: AllPlanPrices :many
SELECT * FROM plan_price ORDER BY plan_id, effective_from;

-- name: AddPlanPrice :one
INSERT INTO plan_price (plan_id, effective_from, amount_cents, reduced_amount_cents)
VALUES (?, ?, ?, ?)
RETURNING id;

-- name: DeletePlanPrice :exec
DELETE FROM plan_price WHERE id = ? AND plan_id = ?;

-- name: CapabilitiesOfPlan :many
SELECT capability FROM plan_capability WHERE plan_id = ? ORDER BY capability;

-- name: AllPlanCapabilities :many
SELECT * FROM plan_capability ORDER BY plan_id, capability;

-- name: AddPlanCapability :exec
INSERT INTO plan_capability (plan_id, capability) VALUES (?, ?) ON CONFLICT DO NOTHING;

-- name: RemovePlanCapability :exec
DELETE FROM plan_capability WHERE plan_id = ? AND capability = ?;

-- name: PlanGrantsOfMember :many
-- The capabilities a member holds through their subscriptions, with the
-- days each subscription runs and the plan it comes from.
SELECT pc.capability, s.starts_on, s.ends_on, p.name AS plan_name
FROM subscription s
JOIN plan p ON p.id = s.plan_id
JOIN plan_capability pc ON pc.plan_id = s.plan_id
WHERE s.member_id = ?
ORDER BY s.starts_on, pc.capability;

-- name: LastChargedPeriodOfPlan :one
-- The latest period posted for any subscription to a plan, or NULL.
SELECT CAST(MAX(e.period) AS DATE_TEXT) AS period
FROM journal_entry e JOIN subscription s ON s.id = e.subscription_id
WHERE s.plan_id = CAST(@plan_id AS INTEGER);

-- name: RecordPlanChange :exec
INSERT INTO plan_change (actor, plan_id, action, detail) VALUES (?, ?, ?, ?);

-- name: PlanHistory :many
SELECT * FROM plan_change WHERE plan_id = ? ORDER BY id;
