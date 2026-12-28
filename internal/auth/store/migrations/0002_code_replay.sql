ALTER TABLE auth_requests ADD COLUMN code_replayed_at INTEGER;
CREATE INDEX access_tokens_auth_request ON access_tokens(auth_request_id);
