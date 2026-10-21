# Operating the application

This guide is for the business owner, shift staff and the person maintaining the service. For first installation, use the [README](../README.md). For release procedures, use [deployment](DEPLOYMENT.md).

The business's saved database settings are authoritative. Bundled JSON files and old screenshots are not a current statement of opening hours, prices, phone numbers or stock.

## Who can do what?

| Action | Owner | Shared kitchen account |
| --- | --- | --- |
| Fulfil/cancel orders and change an order's ETA | Every store | Its one store |
| Change availability, preparation time and operational pause | Every store | Its one store |
| Edit the central menu, store details and opening hours | Yes | No |
| View full history, activity and analytics | Yes | No |
| Manage kitchen credentials and approve/revoke devices | Yes | No |
| Publish/archive stores, impose owner stops and manage privacy | Yes | No |

There are no personal worker/manager accounts or employee role assignments. Each kitchen uses one store-bound login concurrently on owner-approved devices. The owner has a separate administrative login across all stores; the optional provider account is restricted to its financial workspace. Audit records identify the shared account and device, not which employee acted.

## Provider billing

The separate `/provider` workspace has **Обзор / Ставки / Заказы / Расчёты**. Owners use secondary **Расчёты за сервис** at `/owner/billing`. Both see the same contractual ledger; it is not banking, tax accounting or proof that a customer paid at pickup.

After migration `012_provider_billing.sql` and matching backend/frontend deployment, provision the provider from the repository root in PowerShell:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\staff-admin.ps1 -Mode provider -Username provider -DisplayName "Поставщик сервиса"
```

The script reads a password with hidden input; execution-policy bypass applies only to this process. For a hosted target, securely set its direct `DATABASE_URL` and add `-Hosted`. Administrative recovery uses `-Mode provider-recovery -Username provider` and revokes sessions. Never put passwords in command arguments or chat. Sign in at `/provider` or `/kitchen`; provider accounts redirect to their own dashboard.

Owners cannot create/edit/reset provider accounts through staff administration. Provider accounts cannot access kitchen, staff, privacy or support operations. Server/database administrators still control the underlying records; this is not an independently hosted financial ledger.

### Activation and prices

1. Back up and rehearse migrations, then adopt the [reviewed poster menu](MENU_SOURCE.md). Exactly twenty dishes must be identified by source bindings, not guessed categories.
2. Agree the contract, tax/receipt treatment and standing rate-control authority. The UI acknowledgement is not a substitute for that agreement.
3. The owner reviews all current/new prices at `/owner/billing` and acknowledges the one-time increase and provider rate-control terms.
4. The provider reviews and activates at `/provider`. This transaction increases those twenty dishes by 10 ₽ once and sets their rates to 10 ₽ per unit. Drinks and standalone extras start at zero; toppings inside dishes earn no extra fee. A menu edit invalidates the preview; activation cannot repeat the increase.

Migration, account creation and preview do not activate billing. Existing orders remain unbilled, even if completed later. New products start at zero. Subsequent rates are whole rubles from zero to the published item price before extras and do not change selling prices. Reduce the rate before reducing a selling price below it.

### Reconciliation

- Checkout freezes rates; completion accrues `quantity × rate` once. Cancelled orders earn nothing. Financial views exclude customer names, comments and receipt tokens.
- Earnings use completion dates in Moscow; ordinary analytics still use creation dates. Amounts on unfinished orders are expectations, not debt. Staff-reported collection is not verified payment.
- Issue completed Monday–Sunday weekly statements in **Расчёты**. Statements remain fixed; export CSV copies for accounting. Later corrections are separate entries in the later week.
- Either party can request quantity-based refunds or signed monetary corrections with a structured reason. Only the provider approves/posts them. Negative amounts reduce the debt; requests alone have no financial effect.
- Owners report transfers; only provider confirmation reduces the balance. The provider can record an otherwise unreported receipt directly. Partial payments allocate to oldest issued statements; overpayments remain credit. Reverse a confirmed payment through an opposite entry, never deletion. References are operation identifiers, not people/card details.
- Store filters narrow earnings and order entries. Statements, transfers and the overall balance are labelled business-wide. Use date ranges and pagination to inspect older records. Same-scope refresh failures retain explicitly stale data rather than showing zero.

Financial API amounts are integer **kopecks**; menu prices/rates remain integer rubles. Writes require password confirmation within five minutes. Retrying a failed confirmation dialog retains the same action key; inspect the history before abandoning an ambiguous transfer and entering it again.

Receipt expiry deletes detailed billing order records and lookup links. Non-personal entries, rate history, aggregated product quantities, statements and balances survive. Later CSV exports contain summary rows where receipt details expired. Keep statutory archives in accounting systems and approve financial retention arrangements before real billing.

## Refresh behaviour and resource use

Ordinary customer/owner pages suspend automatic network reads while hidden or offline and refresh on return. The location list refreshes every 30 seconds only while the picker is open; selected-store menus check small metadata at that interval and download full products only after a revision change. Checkout/public documents are loaded on entry rather than continually fetched. Private tracking checks every five seconds only while visible and stops after collection/cancellation/expiry; tracking/history never load a surrounding menu. A hidden customer page is not a background notification channel.

Owner live store summaries refresh every 15 seconds only on Overview/Stores. Overview coverage is every 30 seconds; reports, recent history/activity and Telegram health are every 60 seconds. Historical report ranges, older history pages and menu editing load on entry or manual refresh; successful writes refresh dependent sections. Support and billing retain their visible-only intervals.

Browser kitchens keep five-second queue checks in the background for alerts. Updated APKs use their native feed/heartbeats and revision hints instead of duplicate WebView polling; old APKs retain fallback. Full queues contain only active orders unless a closed-order filter is selected. These optimizations reduce work, but a continuously running kitchen can still exceed Netlify's legacy 125,000-invocation allowance. The VPS worker/installation avoids that specific serverless quota; measure actual server load separately.

Apply migration 015 and matching backend/frontend before installing APK 1.0.3+. Refresh existing browser tabs/pull-to-refresh the APK after release; already-open old JavaScript retains its previous polling. Preserve native permission, repeating-sound and physical-device acceptance checks.

## Begin a shift

1. Open `/kitchen` or the private Android app and sign in with the shared login for this store. The owner has a separate administrative login.
2. On a new installation, ask the owner to approve the displayed device code. Approval is business-wide; the store's credentials determine its permitted queue. Shared kitchen passwords are controlled by the owner.
3. Check the pickup address, intake state, preparation estimate and active queue.
4. Keep the kitchen page open on a powered, connected device.
5. Kitchen sound starts enabled. If the browser displays an activation control, tap it or interact with the page. Verify device volume and use visual queue notices too.

Browser audio repeats every 15 seconds while any order is **new**, including orders already present at login/reload. Viewing it or editing its ETA does not silence it; starting preparation/cancelling does. An outage preserves alerts for the last known unattended orders and labels that state unconfirmed. Stopping monitoring is explicit and leaves a warning; there is no saved permanent mute.

For locked-screen operation use the [private Android app](../android-kitchen/README.md). Entering an authenticated shared kitchen starts monitoring automatically after its initial permission/battery/speaker checks. Confirm the Android monitoring notification and visible sound state before the shift. Browser login unlocks audio during the login gesture, but browser audio remains subject to tab suspension/autoplay restrictions. Customer tracking has no sound or vibration.

### Shared kitchens and devices

Owners manage **Доступ → Кухни и устройства**: create one shared login per store, approve pairing codes, rotate its password, end all store sessions or revoke one device. Passwords appear once. Shared kitchens can fulfil orders, set ETA/availability and operational pauses, but cannot manage content/prices, hours, people, reports, owner stops or their own credentials. Only owners administer store settings, menu content and reports.

Remembered kitchen login has a **30-day absolute deadline**; renewable short sessions do not extend it. Rotation/disabling ends that store account's browser and native access. Revoking a lost device affects that device across this business. To move a tablet, log out/switch point and enter the destination credentials; other devices remain signed in. Audit entries identify the shared account and device, never an individual employee.

Migration `014_shared_kitchen_only.sql` disables old personal worker/manager accounts and revokes their sessions, preserving historical audit references. Runtime checks also reject these logins, including manually reactivated rows. The old personal-account creation/edit/reset endpoints return 410; `staff-admin -mode import` is retired. Rotate shared credentials when staff leave or a password may have escaped, and revoke missing devices. Re-enter the new password on retained approved tablets. Keep owner credentials private.

The owner overview shows coverage, including no connected devices. Heartbeats are every 15 seconds; devices become offline after 60 seconds. These are software checks, not proof of audible delivery. **Intake continues while kitchens are offline.** Check overdue queues and resolve warnings promptly.

### Tablet queue

At 1100+ CSS pixels the board has independently scrolling **Новые / Готовим / К выдаче** lanes; at 800–1099 it keeps new orders beside a switchable preparation/ready pane. Smaller screens use status filters and a persistent new-order notice. Primary controls are at least 56px; custom ETA/cancellation use accessible sheets. Test actual CSS viewport/display scaling, not physical resolution.

### Toppings

Owners use **Общее меню → Добавки и соусы** for business-wide composition, photos, prices, portions and dish assignments. Store kitchens use **Стоп-лист** for local product/topping availability, with separate switches for legacy per-dish extras. One local canonical topping switch controls both extra and standalone sale. Each selected topping is one portion per dish, multiplied by dish quantity. New products and toppings start unavailable in all locations. Deletion in the owner menu affects every location; historical receipts retain snapshots. Menu copying is retired. See the [current importer and migration instructions](MENU_SOURCE.md#current-business-wide-catalogue).

## Handle orders

The normal sequence is:

`new → preparing → ready → completed`

The Russian controls guide staff through starting preparation, marking ready and confirming collection. Any active order may be cancelled with a nonempty, customer-visible reason. Completed/cancelled orders cannot be reopened through the API.

- The queue includes all active orders, even old ones, plus up to 300 recently closed orders from the last 24 hours.
- Queue counters filter new, preparing and ready orders. Search helps find an order number or guest name.
- An order's **5 / 10 / 15 / 20 / 30 мин** shortcuts update its ETA immediately, measured from now. A custom ETA accepts 1–120 minutes.
- Settings preparation presets are different: they edit a draft and require **Сохранить настройки** (Save settings).
- Cancellation suggestions only fill the reason. Review and confirm; never put private customer details into a public cancellation message.
- Collect payment at pickup. Marking an order completed records fulfilment, not a verified cash-register transaction.

An overdue marker compares the current state/time with the estimate. Updating an ETA does not rewrite the original promised ETA used for reporting.

## Availability and intake

There are several independent reasons a store may reject new orders:

| State | Meaning | Who resolves it |
| --- | --- | --- |
| Archived | Store is retained for history but not trading | Owner |
| Unpublished | Store is a draft or hidden | Owner |
| Privacy unpublished | Business documents are not published | Owner |
| Owner stop | Business-level stop on that store | Owner |
| Operational pause | Shift temporarily stopped intake | Assigned staff or owner |
| Outside hours | Current Moscow time is outside its schedule | Wait for opening or have the owner correct the schedule |

Removing one blocker does not remove the others. Kitchen accounts can lift an operational pause but cannot override an owner stop. Accepted orders remain available for fulfilment while intake is stopped.

## Products and store settings

Only owners edit the business-wide menu at /owner/menu. Only owners edit store settings. Shared kitchen accounts use their store’s stock and operations controls.

- Availability switches change whether a product can be ordered. Wait for success before assuming stock changed.
- Product options have stable IDs, labels and integer-ruble prices; zero can represent a free change.
- Existing receipts preserve purchased names, prices and options after edits.
- Permanent product deletion requires confirmation. Prefer availability-off for a temporary stock shortage. Deletion does not rewrite old orders or accepted retries.
- Enter confirmed ingredients/allergens only; blank is preferable to invented food-safety information.
- Opening hours are Moscow time. A closing time before opening means an overnight shift.
- Enabled scheduling with no days closes intake. Disabled scheduling leaves intake under manual pause controls.
- **Как в понедельник — на всю неделю** copies Monday into the draft, including weekends; review before saving.

## Owner workspace

Owners have four main destinations:

- **Обзор** (Overview): problems needing attention, current store queues, today's figures and recent activity.
- **Точки** (Stores): search/filter stores, open their kitchens and manage lifecycle actions.
- **Доступ** (Access, `/owner/staff`): shared store credentials, device pairing, password rotation and revocation.
- **Аналитика** (Analytics): metrics, order history and activity.

The shared **Точка** (Store) selector defaults to all stores and is preserved in navigation URLs. The Access screen filters kitchens/devices by the selected store; device approval remains valid across this business.

**Персональные данные** is a secondary destination in the sidebar or mobile account menu. It applies to the entire business.

### New stores

Create a store as an unpublished draft. Configure its address, settings, local availability and shared kitchen access before publication.

The menu is shared across the business. Owners edit it through **Общее меню**; each kitchen sets local availability in **Стоп-лист**. Existing conflicting versions need explicit owner review before unifying them.

Archival preserves history/analytics and prevents new ordering. The server refuses archival while active orders remain.

### Reporting definitions

Reports use orders' creation dates in Moscow time. Available ranges are Today, 7 days, 30 days and custom dates bounded by the API.

Completed-order value is the sum of completed order totals; it is **not verified revenue, profit or financial reconciliation**. Timing reports use recorded events and the initial promised ETA, include sample counts and omit unavailable historical measurements. Archived aggregates are combined with retained orders without double counting.

## Accounts and password recovery

Kitchen passwords are randomly generated and shown once. They are shared by approved devices for one store and may only be changed by the owner. Rotate them when staff leave, then sign in again on retained devices; revoke lost or untrusted devices separately.

The owner changes their own password from the labelled account menu. Provider credentials remain CLI-managed. Personal passwords cannot be viewed; password changes replace the current session and revoke the others. Owner/provider sessions last up to 12 hours. Remembered kitchen access has a fixed 30-day deadline.

For a locked-out owner on the local Compose installation:

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\staff-admin.ps1 -Mode recovery -Username owner
```

For a hosted database, follow [direct owner administration](DEPLOYMENT.md#owner-administration). Do not point a recovery command at a database merely because its credentials happen to be in your shell.

The app protects the last active owner. Sensitive owner actions may ask for password confirmation again after five minutes.

## Backups

Start the local daily backup service without changing frontend mode:

```powershell
docker compose -f compose.yaml -f compose.vite.yaml --profile operations up -d backups
```

It writes restricted PostgreSQL custom-format archives into ignored `backups/`, verifies their archive listing, and updates `backups/last-success`. It runs immediately and then daily, retries failures after a minute, and prunes this service's complete/incomplete dumps older than approximately 14 days before each attempt.

Take an extra backup before a migration, import or risky configuration change:

```powershell
docker compose -f compose.yaml --profile operations run --rm backups --once
```

Success means “a readable dump was made”, not “restoration was proven”. The health check becomes unhealthy when the last successful marker is older than about 25 hours.

Keep encrypted off-machine copies with a defined expiry and restricted access. A local folder does not protect against losing the computer. Provider snapshots/replicas need their own retention configuration. Protect the stable signing key and independent deletion journal separately.

### Rehearse a restore

Use a separate disposable database, not a new schema inside the live shop. These commands create no frontend/API service:

```powershell
docker compose -p shawarma-restore-check -f compose.e2e.yaml up -d db
docker compose -p shawarma-restore-check -f compose.e2e.yaml cp ./backups/CHOSEN_ARCHIVE.dump db:/tmp/check.dump
docker compose -p shawarma-restore-check -f compose.e2e.yaml exec -T db pg_restore --exit-on-error --no-owner -U shawarma -d shawarma_test /tmp/check.dump
docker compose -p shawarma-restore-check -f compose.e2e.yaml exec -T db psql -U shawarma -d shawarma_test -c "SELECT count(*) FROM orders;"
```

Replace `CHOSEN_ARCHIVE.dump` with the reviewed file. Inspect settings, receipts and migration history too. A successful count is only a basic restoration check.

A database restored from personal-data backups must remain inaccessible until the [privacy restore gate](PRIVACY_OPERATIONS.md#restore-without-resurrecting-erased-data) has replayed the independent journal and drained overdue cleanup. This rehearsal does not authorize serving restored customer data.

After the isolated check:

```powershell
docker compose -p shawarma-restore-check -f compose.e2e.yaml down
```

Its tmpfs database is discarded. Do not change the project name to the real shop.

## Monitoring and maintenance

```powershell
docker compose -f compose.yaml -f compose.vite.yaml --profile operations ps
docker compose -f compose.yaml logs --tail 100 api backups
```

Check both `/api/health` and a real data endpoint such as `/api/stores`. Health checks PostgreSQL connectivity; it does not validate every migrated table.

The standalone server cleans expired sessions/security counters at startup and hourly. Privacy erasure and receipt archival use the separate CLI and must be explicitly activated. **Do not enable `ORDER_RETENTION_DAYS`: that old deletion path is retired.**

Arrange external uptime/backup alerts and an incident contact before launch. No external monitoring destination is configured by the source code. Serverless functions do not inherit the standalone maintenance loop or the local backup container.

Go avoids logging bearer URLs and database-error contents; nginx suppresses API URL logs. Review hosting/proxy logs separately. Never share logs containing cookies, connection URLs or private tracking tokens.

## Customer help and owner replies

Guests open **Помощь** in the customer interface or `/help`. FAQs work without signing in or sending data. `/tg/help` uses the same feature; the bot's `/help` command and the help button in a new `/start` reply open it. Messages typed directly into the bot are not forwarded to the owner.

To enable requests after migration `009_support.sql`, review the support-processing option and draft texts in **Персональные данные → Документы**, approve the actual processing arrangements (including minors), and publish a new version. Previous publications stay immutable. The independent deletion journal must be configured. This is an explicit operator action; installing code does not publish documents or activate cleanup.

The owner opens **Сообщения гостей** from the desktop secondary navigation or mobile account menu. `/owner/support` supports store/status filtering, older pages, replies and closing a conversation. Shared kitchen accounts have no access. A new customer message reopens a closed conversation. Closing it does not delete it or change an order.

Guests check replies through a private link saved in their browser, or the same link in the Mini App. No email, telephone number, Telegram profile or automatic support notification is collected/sent. The guest should copy their link before clearing browser storage. A link grants access to its conversation, so it must not be shared. Support is asynchronous and is not an urgent cancellation channel.

Conversations expire 30 days after creation, even if there are later replies. Guests can download or erase their conversation through **Ваши данные и личная ссылка**. Owner erasure requires password confirmation and a verified request/operator procedure. Expired/erased conversations deny access immediately; activated privacy maintenance removes expired text and journals deletions for restore replay. Minimal consent evidence is separate from content. See [privacy operations](PRIVACY_OPERATIONS.md).

## When something fails

- **API 404 on a newly added feature:** check that the Go binary was rebuilt.
- **Health is 200 but menus/privacy return 500:** check the intended database's migration ledger and application release.
- **Login disappears on refresh:** check `/api/auth/me`, cookie delivery, HTTPS flags, origin and account revocation. A network failure is not proof that the password changed.
- **Cannot accept new orders:** inspect all intake blockers, including privacy publication.
- **Unknown/expired guest link:** customers need their original private link; numeric lookup is deliberately unavailable.

Use the [development troubleshooting table](DEVELOPMENT.md#common-development-problems) or [deployment guide](DEPLOYMENT.md#troubleshooting) for the relevant environment.
