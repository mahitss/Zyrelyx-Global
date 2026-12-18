-- M001.2: events need a pre-delivery status, and HMAC verification needs the
-- signing secret. The hash stays in upstream_secret_hash. The secret itself is
-- stored only as AES-256-GCM ciphertext.

ALTER TABLE routes
  ADD COLUMN upstream_secret_enc text;

ALTER TABLE routes
  ADD CONSTRAINT routes_upstream_secret_enc_present CHECK (
    upstream_secret_enc IS NULL OR char_length(upstream_secret_enc) > 0
  );

ALTER TABLE webhook_events DROP CONSTRAINT webhook_events_status_check;

ALTER TABLE webhook_events
  ADD CONSTRAINT webhook_events_status_check CHECK (
    status IN ('received', 'delivered', 'dlq', 'healing', 'replaying', 'failed')
  );
