-- Downgrading discards budget reservations and upstream counters. Take a backup.
ALTER TABLE model_call_ledgers DROP COLUMN provider_requests;
DROP TABLE evaluation_budget_usage;
