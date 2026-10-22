# Developer and agent handoff

Read this file before making changes. Keep it concise and current; put durable explanations in the linked guides, not a running transcript of work.

## Project

This is an existing **React/TypeScript + Go + PostgreSQL** pickup-ordering application. Continue the implementation in this repository. It is not a Sites/Floot-hosted project; do not register or publish a replacement site.

One deployment/database serves one business with multiple stores. Customers are guests and pay at pickup. Access uses a personal owner login, one shared kitchen account per store on approved devices, and an optional separate provider account. Personal worker/manager accounts are retired.

Use [README.md](README.md) as the documentation entry point. Development, operations, API, design, testing, deployment and privacy each have their own guide.

Read [architecture and placement rules](docs/ARCHITECTURE.md) before adding or moving modules.

## Current scope and decisions

- First-time customers choose a pickup point using the map/list picker; `/locations` always reopens it. The header opens the same picker. Keep its map visible, omit search for the small store list and show intake hints only for unavailable points; selection uses a clear indicator rather than repeated labels. Keep explicit store/QR links, per-store baskets and frozen checkout attempts. Location permission is gesture-only; never persist guest coordinates. Store pins/landmarks/entrances are owner settings, not kitchen controls.
- `/orders` holds browser-local history. Private links use `/track#TOKEN`; order numbers are not lookup credentials.
- Customer help is `/help` (also `/tg/help`); `/owner/support` is the owner-only inbox. FAQs work without support publication. Conversations require published support consent, use separate private tokens and expire after 30 days from creation. Text never goes into audit details, order alerts or browser storage. Bot `/help` opens the Mini App; direct bot text is not an inbox. No automatic support-reply notifications.
- Optional `/tg/*` customer Mini App shares ordering, with separate memory-only Telegram auth and per-order opt-in alerts. Disabled by default; see [Telegram setup](docs/TELEGRAM.md). Preserve accepted retries before Telegram/session/version guards. No synced customer history, profile import or staff access. Telegram mappings expire seven days after closure; include them in journal replay. Live-bot/device and hosted-scheduler checks are separate release gates.
- All Telegram sends, including command replies, use the durable outbox and shared bot/chat gates. Preserve global `retry_after` cooldowns, recoverable configuration pauses and `telegram_reply` journal replay. The VPS worker drains asynchronously; Netlify needs its opt-in dispatcher. Owner recovery requires recent password confirmation and bot-identity verification. One bot must not serve independent environments/databases.
- Incoming Telegram updates default to webhooks; migration 016 adds optional VPS-only `TELEGRAM_UPDATE_MODE=long_polling`, a single leased receiver and transactional cursor advancement. Preserve queued withdrawals during cutover and never acknowledge failed handling. `TELEGRAM_API_IPV4` is an explicit temporary route pin with normal Telegram TLS verification, not a new API host. Remove it after routing recovery; see the Telegram guide.
- Staff enter at `/kitchen`. Owner routes are `/owner`, `/owner/stores`, `/owner/staff`, `/owner/analytics` and secondary `/owner/privacy`.
- Checkout collects no customer name; pickup uses the order number. Optional preparation comments require separate consent. Preserve legacy name fields in historical orders and exact frozen retries. Unpublished privacy documents block new intake.
- Privacy erasure requires explicit activation and maintenance; document publication does not enable it.
- Kitchen sound is implemented and starts enabled. **Customer sound/vibration was removed by the user.** Do not restore it implicitly.
- Trial kitchens use one store-bound shared account and owner-approved devices; only owners retain personal business administration. Remembered access has a 30-day absolute deadline. Password rotation/device revocation must stop web access and native monitoring. Audit the account and device, not a claimed employee identity.
- Kitchen alerts repeat every 15 seconds until no `new` orders remain. Offline devices do not stop intake. See `android-kitchen/README.md` for signing, installation and mandatory actual-tablet acceptance. Never commit signing secrets or claim unconditional sound delivery.
- Polling is visible/online-only by default; browser kitchen queues explicitly retain background checks. Migration 015 adds transactional store revisions: menu pages check metadata every 30 seconds, full catalogues only after changes; receipts never fetch menus, terminal receipts stop refreshing. APK 1.0.3+ negotiates revision synchronization through the native bridge; healthy native monitoring replaces WebView queue/menu timers. Older APKs and stale feeds retain fallback. Preserve schedule-boundary refreshes, immediate authorization, frozen retries and repeating audio. Netlify's minute Telegram adapter still costs two function invocations per tick; do not disable notification recovery implicitly.
- Menu content/prices are business-wide, controlled only through `/owner/menu`. Kitchens use local **Стоп-лист** availability, including extras; store content-write aliases and menu copying are retired. New offers start unavailable. Preserve store product/option IDs, receipts and retries. Canonical toppings share local availability between extras and standalone sale. Migration 011 flags conflicting old variants for owner review; never choose a price/recipe silently. Use `catalog-import` preview/apply for reviewed imports after this migration, not legacy SQL helpers.
- Olive/Lobster branding is an opt-in `?brand_preview=olive` sample pending owner approval; Inter stays operational. Do not activate it globally before that review.
- Provider billing is opt-in: `/provider/*` uses a CLI-provisioned account separate from ownership; `/owner/billing` gives shared visibility and transfer/correction requests. Migration 012 leaves billing off and prices unchanged. Exact poster preview → owner acknowledgement → provider activation adds 10 ₽ to 20 dishes once. Snapshot rates on acceptance; accrue once on completion, never retroactively. Later rates do not change prices. Receipt expiry removes billing details/mappings without losing financial totals. No bank verification, online payments or tax accounting; see [billing setup](docs/OPERATIONS.md#provider-billing).
- AI, delivery, online payments, customer accounts, Web Push/SMS, two-factor authentication and email invitations are outside the current implementation.
- Local development uses the base Compose file **plus `compose.vite.yaml`**. Go is not hot-reloaded.
- VPS setup uses `compose.yaml` + `compose.privacy.yaml` + `compose.vps.yaml`: explicit migrations, private database/API, opt-in `public` HTTPS ingress. `scripts/setup-vps-env.sh` is fresh-install-only and refuses to replace secrets. Follow [deployment](docs/DEPLOYMENT.md#ubuntu-vps-fresh-installation); preparation does not authorize public launch or privacy activation.
- Fresh VPS content transfer uses `scripts/prepare-vps-transfer.mjs` plus `catalog-import -mode poster`; preview, back up and apply its separate settings/menu/stock stages while private. It exports only published public content, refuses canonical toppings and conflicting targets, and leaves points unpublished. Never substitute the legacy pre-011 SQL helper.
- Netlify/Go/Neon is the existing demonstration deployment, with a separate repository/site/database per business. Russian real-data production infrastructure remains an unresolved launch requirement. Do not silently substitute a host or deploy.

The supplied shop is Я@Ша at Белорусская ул., 4, Saint Petersburg. Original brief: Я люблю шаверму, daily 11:00–22:00 Moscow time. Current database settings override historical setup files. The owner-approved live list is `config/menu-pickup.json`: the printed poster's 20 dishes and three drink entries, one club sandwich with chicken/egg choice and no duplicate old versions. Use explicit `catalog-import -mode poster` preview/apply for reconciliation; do not resurrect the 21-item Eats or 19-item Maps reference snapshots. Keep original receipts and matched local IDs/stock. Nutrition has an explicit basis; required/min/max modifier rules must be checked on both client and server. Never invent prices, phone numbers, ingredients, allergens or standalone topping portions; see [menu source](docs/MENU_SOURCE.md).

## Before editing

1. Inspect `git status --short`; preserve user edits and reversions.
2. Read the relevant guide and source. Runtime files and migrations take precedence over outdated notes.
3. Use isolated data for mutations/tests. Do not reset the shop database or run fixtures against production.
4. For UI work, follow [design rules](docs/DESIGN.md), Russian labels, rubles, Moscow dates and accessible mobile controls.
5. Change only what the task needs. Keep routine logs/screenshots under ignored `artifacts/`.

Do not print `.env`, passwords, cookies, tokens or connection URLs. Do not commit those files or include them in Docker images. Do not send messages to owners/prospects, publish documents, activate retention or deploy without the corresponding user instruction.

## Code landmarks

| Code | Responsibility |
| --- | --- |
| `src/app/` | Website/Telegram entry points, route/provider composition, customer/staff layouts and recovery |
| `src/features/cart/cart.tsx`, `src/features/checkout/checkoutAttempt.ts` | Store baskets and exact-payload retry state |
| `src/features/orders/orderHistory.ts`, `src/features/orders/useSavedOrders.ts` | Private-link history and legacy metadata recovery |
| `src/features/auth/`, `src/features/owner/` | Staff authentication and owner workspace |
| `src/features/auth/authContext.ts`, `src/features/auth/storeContext.ts`, `src/features/owner/ownerContext.ts` | Dependency-only context identities/hooks |
| `src/features/kitchen/useKitchenSound.ts`, `src/shared/hooks/usePolling.ts` | Kitchen audio and nonoverlapping polling |
| `backend/internal/app/api.go`, `http.go` | Route registration/middleware and HTTP validation/error responses |
| `accounts*`, `auth*`, `catalog*`, `orders*`, `reports*`, `stores*` in that directory | Focused account, menu, checkout, reporting and store operations; `*_http.go` handles HTTP, `*_store.go` handles transactional storage |
| `privacy*.go` in that directory | Documents, requests, retention, journal and evidence |
| `backend/internal/database/` | PostgreSQL connection lifecycle and embedded `schema.sql`/`migrations/*.sql` |
| `backend/cmd/` | Server, migration, account, maintenance and function entry points |
| `kitchen_devices.go`, `toppings.go` | Shared device authorization/health and store toppings |
| `android-kitchen/` | Restricted WebView, Keystore, foreground monitor and native audio |

Keep auth context imports acyclic: screen/provider component files must not define the context identity imported by their descendants. That formerly caused “Missing staff authentication” during Vite refresh. Error recovery must not clear saved orders or resubmit checkout.

## Structure rules

- Group frontend work under `src/features/<domain>/`; keep related UI, logic, tests and scoped styles together. Do not recreate a global `pages/`, `ui.tsx`, `utils` dump or a large export barrel.
- Use `src/app/` to compose features. Features must not import `app/`; `src/shared/` must not import features or application code. Peer-feature dependencies must remain acyclic.
- Use `@/` imports across boundaries; keep React component filenames PascalCase and hooks/helpers camelCase. Context identities stay in dependency-only modules.
- Put pure calculations in plain `.ts` modules; storage/network/hooks belong to their feature, not a misleading generic helper. Shared API contracts and formatting stay dependency-light.
- Keep Go commands thin. Database infrastructure belongs in `internal/database`; application files use domain prefixes and separate HTTP adapters from storage where practical. Keep cross-domain checkout/privacy transactions together rather than introducing package cycles or partial commits.
- Keep root build/Compose/provider entry files discoverable. Durable guides belong in `docs/`; generated output and review material stay ignored.
- After moving files, update entry points, aliases, mocks, HMR probes, Docker/CI inputs and documentation links. Run `npm run check:structure` (included in `npm run check`), affected backend tests and isolated browser regressions.

## Invariants

- The backend calculates prices. Preserve purchased product/option/name/price snapshots.
- Accepted identical retries return the existing order before current intake/privacy guards. Different payloads or another store with the same key conflict. Preserve legacy fingerprints.
- Ambiguous network/429 failures must retain the frozen payload, store and key.
- Every staff resource operation includes the authorized store constraint, including legacy aliases.
- Shared kitchens use narrow availability/operations PATCH requests; they cannot edit prices or lift owner stops.
- Migration 014 disables personal non-owner accounts and revokes their sessions without deleting audit actors. New logins and every request reject retired account types even if a row is manually reactivated. Personal account-write aliases return 410; do not restore the old staff form or import command.
- Password/access changes revoke sessions. Protect the last active owner. Never expose existing passwords.
- Staff writes require the configured Origin. Cookies are HttpOnly, SameSite=Strict and Secure on HTTPS.
- Keep `SESSION_SECRET` stable: tracking/retry derivation, privacy journal integrity and keyed digests depend on it.
- Never fabricate historical preparation events from `updated_at`.
- Active orders must not be removed by routine retention. Keep legacy `ORDER_RETENTION_DAYS=0`; nonzero deletion is retired.
- Restore with traffic blocked, the independent current deletion journal and its original key. Replay and drain retention before reopening; see [privacy recovery](docs/PRIVACY_OPERATIONS.md#restore-without-resurrecting-erased-data).
- Add migrations; do not rewrite migrations already applied to a database.

## Work and verification

The primary commands are in [development](docs/DEVELOPMENT.md) and [testing](docs/TEST_RESULTS.md). Use the explicitly named `shawarma-review` disposable project for browser/database checks. Never remove volumes to switch frontend modes.

On this Windows workspace, use `Get-Content -Encoding UTF8` for Russian files. Docker may require execution approval. Portable Node/Go tools may exist, but do not assume a host npm installation. Quote paths containing spaces.

Verify changes appropriate to their scope and state what was actually run. Do not cite old test totals as proof of the current revision. Hosted configuration, migrations and CI/Netlify publishing controls must be checked separately; a push can trigger production publishing even if GitHub tests later fail.

## Documentation and local material

Use English explanations with exact Russian UI labels where helpful. Keep setup commands executable, identify their working directory and distinguish local/demo/production. Do not add routine implementation diaries or operator-specific data to tracked documentation.

Pitch scripts/media, meeting documents and outreach workbooks stay ignored. Preserve `scripts/pitch/`, `Dockerfile.pitch*`, `compose.pitch*.yaml` and `artifacts/` exclusions. Do not regenerate an outreach workbook over actual notes.

Local media tooling/cache is under `E:\\shawarma-pitch-tooling`; Docker storage was moved to E:. Do not move disks, prune volumes or download large speech models as routine app maintenance. Details belong in the local [pitch guide](docs/PITCH_VIDEO.md).
