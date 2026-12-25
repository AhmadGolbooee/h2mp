-- Migration 0014: recoverable encrypted subscription token ciphertext so the
-- authenticated Web Panel can display subscription links persistently.
-- Existing rows keep an empty ciphertext and become displayable after rotation.
-- SQLite dialect. Forward-only; migrations 0001-0013 unchanged.
-- h2mp:statement
ALTER TABLE subscriptions ADD COLUMN token_ciphertext BLOB NOT NULL DEFAULT X'';
