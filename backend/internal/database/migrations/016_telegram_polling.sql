-- Opt-in inbound long polling. No bot configuration or delivery is activated.
CREATE TABLE telegram_polling (
 id integer PRIMARY KEY CHECK(id=1),
 next_offset bigint NOT NULL DEFAULT 0 CHECK(next_offset>=0),
 lease text,
 lease_until timestamptz,
 next_attempt_at timestamptz NOT NULL DEFAULT now(),
 last_success_at timestamptz,
 caught_up boolean NOT NULL DEFAULT false,
 error_code text NOT NULL DEFAULT ''
);
INSERT INTO telegram_polling(id) VALUES(1);
