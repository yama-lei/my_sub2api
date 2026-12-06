-- Allow kind='inject' in account_quality_events: per-account context-injection
-- probes (input_tokens compared with the locally counted request).
ALTER TABLE account_quality_events
    DROP CONSTRAINT IF EXISTS account_quality_events_kind_check;

ALTER TABLE account_quality_events
    ADD CONSTRAINT account_quality_events_kind_check CHECK (kind IN ('downgrade', 'probe', 'iq', 'inject'));

CREATE INDEX IF NOT EXISTS idx_account_quality_events_inject_latest
    ON account_quality_events(account_id, created_at DESC)
    WHERE kind = 'inject';
