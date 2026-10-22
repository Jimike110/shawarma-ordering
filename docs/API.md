# API reference

## Refresh and change metadata

Migration `015_polling_revisions.sql` adds store-scoped menu/order revision counters, advanced in the same transaction as changes. Revisions are opaque decimal **strings**, not timestamps, credentials or a durable event log.

- `GET /api/menu/state` and `GET /api/stores/{slug}/menu/state` return menu metadata without `products`: settings, store, intake/privacy readiness, `menu_revision`, and nullable `next_intake_change` (UTC). Published-store visibility still applies to slug routes. Full menu responses include the same metadata. Check the clock boundary as well as revisions: opening hours can change intake without a database write.
- `GET /api/staff/stores/{storeId}/menu/state` provides the same lightweight view under existing current-session/store authorization. All protected responses remain `no-store`.
- `GET /api/staff/stores/{storeId}/orders?scope=active` returns only new/preparing/ready orders. Omitting `scope` preserves the existing active-plus-recent-closed queue and worker history limits. Other scope values are rejected. The legacy kitchen alias follows the same rule.
- The restricted native alert feed retains `orders`, `store_id` and `server_time`, adding `sync_protocol:1`, `orders_revision` and `menu_revision`. It contains no customer fields. Native credentials still cannot fetch full menus/orders or perform mutations.
- Published `/api/privacy/versions/{id}` responses are immutable and publicly cacheable. Current publication, sessions and private receipts are not cached by that rule.

Browser reads pause while hidden/offline except explicitly enabled browser kitchen monitoring. Failed periodic reads back off, honor `Retry-After`, and stop on access denial/expired or missing resources until explicit retry. Successful terminal receipts never restart periodic reads on tab activation. Checkout retries retain their original payload/key independently of read caching.

The same Go handler is used by the standalone server and Netlify adapter. Route registration in [api.go](../backend/internal/app/api.go) is the authoritative list.

All routes below include `/api`. JSON bodies require `Content-Type: application/json`. The decoder rejects unknown fields, extra JSON values and bodies over 32 KiB. Responses are JSON with `Cache-Control: no-store`.

Prices are integer rubles. Timestamps are ISO/RFC3339 values; use Moscow time for business-date reporting.

## Telegram delivery administration

The owner overview uses `GET /api/owner/telegram/health` for business-wide `configured`, `bot_username`, `pending`, `failed`, `oldest_pending_at`, `last_dispatch_at`, `last_sent_at`, `error_code`, `last_error_at`, `paused_code` and `cooldown_until`. Inbound transport adds `update_mode`, `api_ip_override` (boolean only), `last_poll_at` and `poll_error_code`. Counts exclude expired order access and command replies. This reveals no recipient IDs or customer content.

`POST /api/owner/telegram/recover` accepts `{"retry_failed":false}`. It requires owner access, the configured Origin and password confirmation within five minutes. It verifies `getMe` against the configured bot username before resuming a configuration pause. Set `retry_failed:true` to requeue still-eligible failed jobs. It cannot restore erased subscriptions, bypass Telegram cooldowns or interrupt a live dispatch lease; those conflicts return 409. Repeated recovery does not duplicate outbox rows. Ambiguous external delivery can still result in a repeated message.

Checkout/status endpoints and the Telegram webhook enqueue work without waiting for Bot API delivery. The VPS worker sends it asynchronously; Netlify requires its opt-in scheduled dispatcher. `/start`, `/help` and fallback replies use that same queue and limits. See [Telegram operations](TELEGRAM.md#dispatch-and-hosting).

## Authentication and errors

Staff authentication uses the HttpOnly `staff_session` cookie, scoped to `/api`, SameSite=Strict and Secure on HTTPS. Send cookies with same-origin requests. Staff mutations/login require `Origin` to equal `PUBLIC_ORIGIN` exactly.

| Status | Meaning |
| --- | --- |
| 400 | Invalid payload, field or query parameter |
| 401 | Missing/expired login or invalid credentials |
| 403 | Wrong origin, insufficient role/store, temporary-password restriction or recent-password requirement |
| 404 | Missing resource/route, or no published privacy document |
| 409 | State, retry, menu, privacy-version or concurrent-edit conflict |
| 410 | Expired private receipt or unavailable expired-order content |
| 415 | Request body is not JSON |
| 429 | Throttled; respect `Retry-After` |
| 500/503 | Internal/dependency failure; do not treat an ambiguous checkout result as rejected |

Errors normally have `{"error":"Russian explanation"}`. Some 403 responses also have `code`: `reauthentication_required` or `password_change_required`.

For recent-password confirmation, POST `{"password":"…"}` to `/api/auth/reauthenticate`, then resume the original sensitive action once. Confirmation lasts five minutes. Do not generate a different action target/payload while resuming.

## Public routes

| Method | Route | Result |
| --- | --- | --- |
| GET | `/api/health` | PostgreSQL ping: `{"status":"ok"}` or unavailable |
| GET | `/api/stores` | Published, nonarchived pickup stores |
| GET | `/api/stores/{slug}/menu` | Store catalogue, settings and intake |
| GET | `/api/menu` | Legacy original-store catalogue |
| POST | `/api/orders` | Submit/retry a guest order |
| GET | `/api/orders/{token}` | Private status and receipt |
| GET | `/api/privacy` | Current published policy and consent |
| GET | `/api/privacy/versions/{id}` | An immutable published version |

A menu response includes `products`, `settings`, `store`, `accepting_orders`, `intake_message`, `estimated_minutes` and `privacy_ready`. Cooking time is the store's configured `settings.prep_minutes`; `estimated_minutes` mirrors it for compatibility, with no queue-based adjustments. New orders use this duration for their initial promised ready time. Existing order deadlines and explicit staff ETA changes are preserved. Use server intake fields rather than recomputing them from browser time.

Products additionally expose nullable `nutrition` (`basis`: `100g`, `100ml` or `portion`; nullable numeric `calories`, `proteins`, `fats`, `carbohydrates`) and `option_groups` (`id`, `name`, `min_selected`, `max_selected`, `option_ids`). Groups reference the existing flat `options` IDs; checkout payloads remain unchanged. Missing required choices, excessive choices and unavailable options are rejected before a new order is priced. Accepted identical retries still return their original snapshots. Ungrouped options remain optional; canonical topping options are managed separately and cannot be assigned to these legacy-option groups.

Store responses may contain multiple `intake_blockers`: `archived`, `unpublished`, `privacy_unpublished`, `owner_stopped`, `paused`, `outside_hours`. Do not assume lifting one clears all others.

### Checkout

Example for a number-only order; replace product/price/document IDs with the values actually displayed:

```json
{
  "store_id": 1,
  "name": "",
  "note": "",
  "request_key": "11111111-1111-4111-8111-111111111111",
  "items": [
    {"product_id": 1, "quantity": 2, "expected_price": 290, "options": []}
  ],
  "privacy": {"notice_version": 1, "consent_version": 0, "accepted": false}
}
```

`expected_price` is the unit price including selected extras. Go recomputes totals from current product data before acceptance.

| Field/constraint | Rule |
| --- | --- |
| `store_id` | Positive target ID; omission/zero is legacy original store 1 |
| `name` | Current checkout sends an empty string. Legacy clients/retries remain supported: optional, trimmed, at most 60 Unicode characters |
| `note` | Optional; trimmed; at most 500 Unicode characters |
| `request_key` | 32–80 ASCII letters/digits/hyphens |
| Basket | 1–30 distinct variant lines, up to 20 units each, 50 total units |
| Selected options | At most 12 unique IDs per line; known product options only |
| Optional fields | Any entered name/note requires accepted separate consent for the current displayed version |

Current clients must submit `privacy.notice_version`. If optional fields are entered, set `accepted=true` and `consent_version` to the published version accepted by the customer. Never check consent automatically.

**Freeze the entire submitted payload**, including store, prices, options and privacy versions, alongside its request key. After response loss, network errors or 429, retry that exact attempt.

An accepted identical attempt is returned before today's intake, prices or policy are checked. Different content or another store with the same key conflicts. An expired replay marker must not create another order. Legacy accepted fingerprints remain supported; a new outdated client must refresh.

Checkout/product edits serialize on the store row. Orders retain purchased product/option names/prices and the pickup-location snapshot.

### Private links

The frontend link is `/track#TOKEN`; only the API request includes the bearer token in its path. The token is derived with the stable server key and only its hash is stored. Order numbers alone cannot retrieve receipts.

Tracking excludes customer name/note, internal ID and bearer token. Staff responses may contain personal fields unless blocked/erased. Do not log bearer URLs or put private links in screenshots/support reports.

After receipt expiry, tracking returns 410 and browser history can retain an honest expired entry. Clearing browser storage removes saved links; there is no customer account lookup.

## Staff authentication

| Method | Route | Body/purpose |
| --- | --- | --- |
| POST | `/api/auth/login` | `{"username":"anna","password":"…"}` |
| GET | `/api/auth/me` | Identity, account type, owner flag and kitchen store/device context |
| POST | `/api/auth/logout` | Revoke current session |
| POST | `/api/auth/change-password` | `{"current_password":"…","password":"…"}` |
| POST | `/api/auth/reauthenticate` | Confirm current password for sensitive actions |

Login limits apply to both client identity and username. Unknown, disabled, retired personal-worker/manager and incorrect-password logins share a public error. Owner/provider sessions last 12 hours; shared kitchen access follows the device-bound 30-day absolute deadline described below. The UI does not issue temporary employee passwords or request employee contact details.

Personal passwords allow 15–128 characters and use Argon2id. Imported bcrypt hashes remain verifiable until replaced. Password/access changes revoke existing sessions. Personal password change issues a replacement current session.

## Provider billing

`account_type: "provider"` is CLI-provisioned, has no owner flag/store memberships, and can use authentication/account endpoints plus `/api/provider/*`. Owner account-management endpoints reject provider targets.

Both `/api/provider` and owner-only `/api/owner/billing` expose GET `/summary`, `/rates`, `/orders`, `/settlements`, `/activation` and `/statement.csv?id=ID`. Safe financial responses omit guest personal fields and private lookup credentials. Filters: `store_id`, `from`, `to` (Moscow dates, at most one year), and `before` for order/entry/rate-history cursors. Defaults are the current week, or the last thirty days for settlements. Statements, transfers and the overall balance remain business-wide.

POST actions require a 32–80 character ASCII alphanumeric/hyphen `key` and recent password confirmation. Identical actor/key/payload retries return the saved result; conflicting payloads return 409. Financial `amount` values are integer **kopecks**; `rate` values are integer rubles.

| POST suffix | Fields beyond `key` | Access |
| --- | --- | --- |
| `/acknowledge` | Preview `hash`, `confirm: true` | Owner |
| `/activation` | Acknowledged preview `hash`, `confirm: true` | Provider |
| `/rates` | `kind: product/topping`, `id`, `rate`, expected `version`, `confirm: true` | Provider |
| `/statements` | `week`: Monday of a completed week | Provider |
| `/adjustments` | `action: request`, structured `reason`; either `billing_order_id`, zero-based `line`, positive `quantity`, or `store_id`, signed `amount`, optional `statement_id` | Owner/provider |
| `/adjustments` | `action: approve/reject`, `id`, `confirm: true` | Provider |
| `/payments` | `action: report`, positive `amount`, `paid_on`, optional `reference` | Owner/provider |
| `/payments` | `action: receive`, same transfer fields, `confirm: true` | Provider |
| `/payments` | `action: confirm/reject/reverse`, `id`, `confirm: true` | Provider |

Adjustment reasons are `refund`, `mistake`, `test`, `other`. PostgreSQL triggers snapshot rates at checkout and create one accrual at completion in the same business transaction. Remuneration never enters guest payloads or public product/tracking responses. Receipt deletion removes billing detail/mappings while preserving non-personal balances. Setup and operational limitations: [provider billing](OPERATIONS.md#provider-billing).

## Store-scoped staff routes

Prefix: `/api/staff/stores/{storeId}`.

“Staff” below means a store-bound shared kitchen account or an owner. Management endpoints require an owner. The internal `worker` role represents a kitchen’s operational permissions; it is not a personal staff account.

| Method | Suffix | Access | Purpose |
| --- | --- | --- | --- |
| GET | `/menu` | Staff | Store catalogue/settings |
| GET | `/orders` | Staff | Active queue + up to 300 recently closed orders |
| PATCH | `/orders/{id}` | Staff | Status/ETA/cancellation |
| PATCH | `/operations` | Staff | Narrow shift controls |
| PATCH | `/products/{id}/availability` | Staff | Availability only |
| POST | `/products` | Retired | 403; use owner business menu |
| PUT | `/products/{id}` | Retired | 403; use owner business menu |
| DELETE | `/products/{id}` | Retired | 403; use owner business menu |
| PUT | `/settings` | Management | Replace editable settings |
| GET | `/history` | Management | Paginated full retained history |
| GET | `/analytics` | Management | Store report |
| GET | `/activity` | Management | Store activity |

`GET /api/staff/stores` lists stores available to the current account. Resource IDs are always constrained by the authorized path store. Query parameters cannot override staff scope. Archived stores remain readable where authorized; store mutations are refused.

### Order and operational payloads

```json
{"status":"preparing","eta_minutes":15}
```

Fields are optional. ETA is 1–120 minutes from now. Valid transitions are `new → preparing → ready → completed`; active orders may become `cancelled`. Repeating a status does not create a transition. Terminal orders cannot reopen.

Cancellation requires `{"status":"cancelled","cancellation_reason":"Reason shown to the guest"}`; the reason must be nonempty and no longer than 300 characters.

Operational PATCH fields: `paused`, `prep_minutes`, `reason`. A pause needs a reason. Availability PATCH is `{"available":false}`. Unknown/restricted fields are rejected; kitchen accounts cannot use these requests to edit prices or owner stops.

### Products and settings

Store settings also accept nullable `latitude`/`longitude` (both present or both null), `landmark` (up to 150 Unicode characters) and `entrance` (up to 300). Coordinates must be finite and within geographic bounds. These fields are returned in public store/menu settings and may only be edited by the existing management settings endpoint. Worker operations payloads cannot change them. Older receipt/settings snapshots may omit them.

Products use `name`, `description`, `price`, `image`, `weight`, `category`, `available`, `sort_order`, `ingredients`, `allergens`, `options`.

An option is `{"id":"extra-cheese","label":"Дополнительный сыр","price":50}`. Preserve stable IDs when changing text/prices. Images accept local `/images/…` or HTTPS paths. Unknown composition fields may stay empty.

Settings use `paused`, `prep_minutes`, `pause_message`, `shop_name`, `address`, `city`, `phone`, `hours_note`, `map_url`, `schedule_enabled`, `demo_mode` and `opening_hours`.

An hours entry is `{"day":1,"open":"09:00","close":"22:00"}`: Sunday=0, Saturday=6, Moscow time, one entry per day. Equal open/close is invalid; earlier closing means overnight. Enabled empty hours close intake; disabled scheduling leaves manual controls.

PUT clients should preserve fields they are not intentionally changing.

## Owner routes

All require an owner session. **R** additionally requires recent password confirmation.

| Method | Route | R | Purpose |
| --- | --- | --- | --- |
| GET | `/api/owner/stores` | | Store states/counts |
| POST | `/api/owner/stores` | Yes | Create unpublished store |
| PATCH | `/api/owner/stores/{id}` | Yes | Publish/archive/owner stop |
| GET | `/api/owner/users` | | Owner accounts only (legacy read alias) |
| POST | `/api/owner/users` | Yes | Retired: 410 |
| PUT | `/api/owner/users/{id}` | Yes | Retired: 410 |
| POST | `/api/owner/users/{id}/reset-password` | Yes | Retired: 410 |
| GET | `/api/owner/menu` | | Business-wide canonical products, including review flags |
| POST / PUT / DELETE | `/api/owner/menu/products[/{id}]` | | Owner-only content management across all stores |
| GET | `/api/owner/menu/toppings` | | Shared topping content and dish assignments |
| POST / PUT / DELETE | `/api/owner/menu/toppings[/{id}]` | | Owner-only topping management across all stores |
| GET | `/api/owner/orders` | | Retained order history |
| GET | `/api/owner/analytics` | | Combined/store report |
| GET | `/api/owner/activity` | | Business/store activity |

Store creation: `slug`, `name`, `address`. Lifecycle PATCH: optional `published`, `archived`, `owner_stopped`, `reason`. Archival conflicts while active orders remain.

Personal staff writes are retired, including forged requests to the legacy aliases. Shared credentials use `/api/owner/stores/{id}/kitchen-access`. Owners use `/api/auth/change-password` for their own password; owner/provider bootstrap and recovery remain administrative CLI operations. Migration 014 revokes old personal non-owner accounts/sessions, and authentication rejects these accounts even if manually reactivated. Stored memberships remain only for historical compatibility.

Menu copy: `source_store_id`, `destination_store_id`, `product_ids`, `request_key`. Copies create new unavailable products and do not synchronize menus.

### Reporting queries

Owner reports/history/activity accept positive `store_id`; omit it for all stores. Invalid values are 400, unknown stores 404. Filtering precedes pagination.

History/activity use a positive `before` cursor, newest first, up to 100 records. History also accepts `status`.

Analytics accepts inclusive `from`/`to` dates in `YYYY-MM-DD`, defaulting to the last seven Moscow dates; the allowed start/end distance is at most 365 days. Metrics group orders by creation date. Values and timing sums/sample counts combine retained orders with archived aggregates. Missing historical timings are not invented.

## Privacy administration

Owner-only, with recent password confirmation where marked.

| Method | Route | R | Purpose |
| --- | --- | --- | --- |
| GET | `/api/owner/privacy` | | Draft, published version and previews |
| PUT | `/api/owner/privacy/draft` | Yes | Save `{revision,draft}` |
| POST | `/api/owner/privacy/publish` | Yes | Publish saved `{revision}` |
| GET | `/api/owner/privacy/retention` | | Preview/activation state |
| POST | `/api/owner/privacy/retention` | Yes | `{enabled,previewed}`; explicit activation |
| GET/POST | `/api/owner/privacy/requests` | Yes | List/create rights cases |
| POST | `/api/owner/privacy/requests/{id}` | Yes | Verified case action |
| GET | `/api/owner/privacy/destructions` | Yes | Paginated destruction-log extract |

Operator fields: `kind` (`company`/`ip`), `legal_name`, `inn`, `registration`, `address`, `contact` (email), `contractors`, `locations`, `staff_basis`, `approved`. Publishing validates completeness and the saved revision. Editing does not change immutable published versions.

Create a case with `store_id`, exactly one of `order_id`/`order_number`, and `kind`: `access`, `correction`, `withdrawal`, `erasure`, `dispute`.

Actions are `verify`, `export`, `block`, `correct`, `erase`, `resolve`. Verification accepts `personal_link_and_purchase`, `in_person` or `existing_contact`. Other actions require a verified case. Correction supplies `name`/`note` and cannot restore an erased/expired purpose. Request listing uses `before` with up to 200 entries. Destruction listing uses `after` event IDs and returns its next cursor.

These endpoints do not verify identity automatically, send correspondence, install a scheduler or sign statutory acts. See [privacy operations](PRIVACY_OPERATIONS.md).

## Shared kitchen devices and toppings

Shared login accepts `device_label` alongside username/password. New devices return **202** with `approval_required`, `pairing_code`, `expires_at` and `device_label`, plus a secure HttpOnly `kitchen_device` cookie. No business data is exposed before approval. Existing approved devices can authenticate at another store without reapproval. Identity adds `account_type` (`person` for owners, `kitchen` for shared store access, or `provider`), `kitchen_store_id`, `device_id` and `device_label`. Shared accounts cannot use personal password change.

| Method | Route | Authorization / purpose |
| --- | --- | --- |
| POST | `/api/auth/device-session` | Origin + device cookie; poll approval, then issue staff session |
| POST | `/api/auth/refresh` | Origin + approved device cookie; renew within original 30-day deadline |
| GET | `/api/owner/kitchen-access` | Owner; shared accounts, devices, online/health flags |
| PUT | `/api/owner/stores/{id}/kitchen-access` | Recent owner confirmation; `{username,active,rotate_password?,end_sessions?}`; saves end existing account sessions; generated `password` shown once |
| POST | `/api/owner/kitchen-devices/{id}` | Recent owner confirmation; `{action:"approve"}` or `revoke` |
| POST | `/api/kitchen-device/native-token` | Approved shared staff session + Origin; restricted native credential |
| GET | `/api/kitchen-device/alerts` | Restricted bearer only; store-bound new-order IDs/numbers and server time |
| POST | `/api/kitchen-device/heartbeat` | Restricted bearer only; native health |
| POST | `/api/staff/device-heartbeat` | Approved shared staff session + Origin; browser health |
| GET | `/api/staff/stores/{storeId}/toppings` | Assigned staff; canonical offers and assignments |
| POST / PUT | `/api/staff/stores/{storeId}/toppings[/{id}]` | Retired; 403, use owner business menu |
| PATCH | `/api/staff/stores/{storeId}/toppings/{id}/availability` | Assigned staff; only `{available:boolean}` |

Health payload: `monitoring`, `audio_ready`, `volume` (0–100), `connection_ok`, `app_version`. Web volume is capability only: the browser cannot measure physical output volume. Device offline threshold is 60 seconds; intake does not depend on coverage. Native credentials cannot authorize full-order or mutation endpoints. Short web sessions expire within 12 hours; refresh never extends the absolute remembered deadline. Rotation/disabling/revocation invalidates refresh and native authorization too.

Topping fields: `name`, `description`, `image`, `ingredients`, `allergens`, `available`, `extra_price`, `extra_portion`, `standalone_price`, `standalone_portion`, `product_ids`. `standalone_product_id` is server-owned. Both prices are integer rubles. Canonical options add optional `topping_id`, `portion`, `available` while retaining existing option ID checkout format. An omitted availability field on legacy options means available. Each option can be selected once per dish; quantities multiply the full unit price. Receipts snapshot product portions and selected topping labels/portions/prices. Full-product saves cannot overwrite canonical extras. Deleting a standalone offer uses the existing authorized product DELETE and removes its current topping relationships.

Menu copying is retired (`central_menu_required`, 403). Store product/topping content-write aliases also return 403, including for owners, so an old local request cannot silently become a global edit. Owners use `/api/owner/menu/*`; IDs there identify masters, while customer/staff store APIs retain existing local offer IDs. Central updates preserve local availability. New products/toppings start unavailable in every store. Shared kitchen accounts have only local availability controls. Legacy per-dish extras use `PATCH /api/staff/stores/{storeId}/products/{id}/options/{optionId}/availability` with only `available`; canonical topping extras must use the shared local topping switch. Accepted retries and historical snapshots remain unchanged.

## Customer support

Migration `009_support.sql` adds separate support records and immutable support-consent text. Customer requests use a random 32-byte private token in `Authorization: Bearer …`; the database stores its hash. The customer URL carries the key only in `/help#TOKEN` (or `/tg/help#TOKEN`). Numeric thread/order IDs grant no customer access. These credentials do not authenticate staff or Telegram notification APIs.

| Endpoint | Purpose |
| --- | --- |
| `GET /api/support/config` | Support readiness and published consent/version; no customer content |
| `POST /api/support/threads` | Create/retry with `store_id` (0 for general), `topic` (`order/menu/technical/other`), `body`, `request_key`, `consent_version`, `accepted:true` |
| `GET /api/support/thread` | Read/export the token-authorized conversation |
| `POST /api/support/messages` | Add/retry `body` + `request_key` to that conversation |
| `DELETE /api/support/thread` | Journalled erasure using the private key |
| `GET /api/owner/support` | Owner-only inbox; validated `store_id`, `status`, `before`; 50 records per page, filtered before pagination |
| `GET /api/owner/support/{id}` | Owner-only full conversation |
| `POST /api/owner/support/{id}` | Owner `action:reply` with `body/request_key`, or `action:close` |
| `DELETE /api/owner/support/{id}` | Owner erasure with recent password confirmation |

Messages are plain text, 1–2000 characters; each conversation allows at most 100 messages. Creation/replies are transactional and key-idempotent, including lost-response retries. A changed payload with the same key conflicts. Accepted creation retries precede current publication checks. Rate limits apply; guest keys and message bodies stay out of logs/audit payloads. No support endpoint changes orders, imports profiles or sends bot messages. Access expires 30 days from creation. Existing conversations can receive replies after new-request intake is disabled, until their expiry or erasure.

## Legacy compatibility

`/api/kitchen/login`, `logout` and `session` alias current authentication. Kitchen order/product/settings aliases remain anchored to original store 1 and enforce current permissions, including DELETE.

Legacy public checkout/menu requests stay anchored to store 1. Compatibility is not an authorization bypass. New integrations should use the current store-aware routes.
