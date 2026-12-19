-- Urgency of notifications (RFC 8030): "high" delivers at once, also in power saving;
-- "normal" lets the device (Apple) hold them back and deliver them later together.
-- The default for all devices is set by the admin; a device can choose its own (NULL = default).
ALTER TABLE retention ADD COLUMN push_urgency text NOT NULL DEFAULT 'high' CHECK (push_urgency IN ('normal', 'high'));
ALTER TABLE push_subscriptions ADD COLUMN urgency text CHECK (urgency IN ('normal', 'high'));
