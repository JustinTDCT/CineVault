-- 0033: Settings → Analysis. Each analysis task (identifying songs by
-- their sound now; duplicates, intros and more later) is on or off for the
-- server (the "analysis" setting) and a library can override it
-- (libraries.analysis: task → true/false; a task not in it follows the
-- server). The server's fingerprint choice moves from the "fingerprints"
-- setting into "analysis".
ALTER TABLE libraries ADD COLUMN analysis jsonb NOT NULL DEFAULT '{}'::jsonb;

INSERT INTO settings (key, value)
SELECT 'analysis', jsonb_build_object('fingerprint', (value->>'enabled')::boolean)
FROM settings WHERE key = 'fingerprints' AND value ? 'enabled'
ON CONFLICT (key) DO NOTHING;

DELETE FROM settings WHERE key = 'fingerprints';
