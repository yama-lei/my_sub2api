-- Allow kind='iq' in account_quality_events: per-account intelligence probes
-- (fixed question set graded locally, one event per reasoning effort and suite).
ALTER TABLE account_quality_events
    DROP CONSTRAINT IF EXISTS account_quality_events_kind_check;

ALTER TABLE account_quality_events
    ADD CONSTRAINT account_quality_events_kind_check CHECK (kind IN ('downgrade', 'probe', 'iq'));

CREATE INDEX IF NOT EXISTS idx_account_quality_events_iq_latest
    ON account_quality_events(account_id, (detail->>'effort'), (detail->>'suite'), created_at DESC)
    WHERE kind = 'iq';
