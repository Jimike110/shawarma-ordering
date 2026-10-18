ALTER TABLE privacy_versions ADD COLUMN support_consent text NOT NULL DEFAULT '';

CREATE TABLE support_threads (
 id bigserial PRIMARY KEY,
 token_hash text NOT NULL UNIQUE,
 store_id bigint REFERENCES stores(id),
 topic text NOT NULL CHECK(topic IN ('order','menu','technical','other')),
 status text NOT NULL DEFAULT 'waiting' CHECK(status IN ('waiting','answered','closed','erased')),
 version_id bigint NOT NULL REFERENCES privacy_versions(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 updated_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '30 days',
 erased_at timestamptz,
 CHECK(length(token_hash)=64)
);
CREATE INDEX support_inbox ON support_threads(store_id,id DESC) WHERE erased_at IS NULL;
CREATE INDEX support_retention ON support_threads(expires_at) WHERE erased_at IS NULL;
CREATE TABLE support_messages (
 id bigserial PRIMARY KEY,
 thread_id bigint NOT NULL REFERENCES support_threads(id) ON DELETE CASCADE,
 request_key text NOT NULL,
 sender text NOT NULL CHECK(sender IN ('customer','owner')),
 body text NOT NULL CHECK(char_length(body) BETWEEN 1 AND 2000),
 actor_id bigint REFERENCES staff_accounts(id),
 created_at timestamptz NOT NULL DEFAULT now(),
 UNIQUE(thread_id,request_key)
);
CREATE INDEX support_message_thread ON support_messages(thread_id,id);
-- Minimal consent evidence is separate from message content and private access.
CREATE TABLE support_evidence (
 thread_ref bigint PRIMARY KEY,
 version_id bigint NOT NULL REFERENCES privacy_versions(id),
 recorded_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '3 years'
);
