# Interface and interaction design

The application should feel familiar to Russian pickup-food customers and practical for staff working a shift. Ordering references include Rostic's, Yandex Go/Yandex Eats and Вкусно — и точка. Use their clarity and interaction patterns as inspiration, not their branding or proprietary assets.

The product is pickup ordering for stores within one business. Design must not imply delivery, online payment, loyalty, AI, push alerts or other absent functionality.

## Visual language

Provider billing has a separate workspace and account identity, never an owner impersonation mode. Distinguish expected remuneration, accrued earnings, reported transfers and confirmed receipt. Rates are internal; customer prices stay unchanged on rate edits. Financial statement/transfer balances are business-wide even when order rows are filtered by store. Keep these scope labels visible and retain the four main owner destinations.

Menu editing belongs to the business-wide owner **Общее меню** screen, visibly labelled **Для всего бизнеса**. Store selection must not narrow a global edit. Kitchen **Стоп-лист** exposes availability switches and search without content/price/deletion controls. Explain that new offers start unavailable and flag conflicting legacy versions for review. Keep the four main owner destinations; expose the shared menu in the header and secondary navigation.

- Load the bundled **Inter Variable** font from `/fonts/InterVariable.woff2`, including Cyrillic. A CSS family name without the font asset is insufficient. Provenance/license: [font credits](../public/fonts/CREDITS.md).
- Use regular/medium body text and restrained semibold headings. Use tabular numbers for times, quantities and money.
- White surfaces, pale grey backgrounds, dark text, subtle dividers and restrained red-orange primary actions.
- Keep catalogue quantity controls neutral; reserve prominent colour for meaningful actions.
- Use compact layouts and readable product photographs, not oversized marketing heroes or decorative dashboard metric tiles.
- Pair status colours with text/icons. Avoid conveying availability or overdue state by colour alone.
- Keep Russian UI labels direct; use rubles and Moscow dates/times consistently.

The font choice was inspired by the supplied Wildberries/RWB careers reference. The bundled font is independently licensed Inter, not a copied proprietary brand font.

### Я@Ша review sample

Append `?brand_preview=olive` to a storefront or kitchen URL and reload to see the proposed shared tokens: primary `#5D6B4B`, supporting olive `#C2C97B`, background `#F4F5EF`, white surfaces, text `#242821`. The banner identifies this as a review sample. Removing the query and reloading restores the current treatment. It is intentionally not enabled globally before owner review.

Locally licensed Lobster approximates the sign's lettering in the sample wordmark/customer display headings; it is not a verified font identification or approved logo. Keep the saved business name and use Inter for prices, forms and kitchen operations. Preserve labelled warning/error/status distinctions. Review the sample with the owner before expanding the treatment.

## Content accuracy

Use locally hosted shop photos whose sources/checksums are recorded in [the menu manifest](../config/menu.json). Do not replace them with generated food, stock photography or runtime Yandex hotlinks.

Prices/photos/portions are a dated import, not a live integration. Current database edits override setup assumptions. Never invent promotions, ingredients, allergens, nutrition, phone numbers or guaranteed preparation times.

Unknown composition/allergen information should be visibly unconfirmed, not inferred from a product name or photo.

## Customer ordering

### Catalogue and store selection

The root route asks first-time guests **«Где заберёте заказ?»** with a map and address list. It may reopen an explicitly remembered, currently accepting store; never silently choose the first store. `/locations` always shows selection, while `/s/:slug` and store QR links open their destination directly. If a remembered location is unavailable, explain it and offer alternatives.

The header's **«Адрес самовывоза»** button opens the same picker in a desktop dialog/full-screen mobile view. Tapping an address previews its location on the map; tapping a pin selects its address. Neither navigates. A single **«Перейти к меню»** button below the map confirms the selected point. Keep this confirmation in the normal scroll flow, without a fixed bottom bar. Closed/paused stores remain labelled and browsable; unpublished/archived stores stay hidden. Preserve baskets when switching and leave accepted orders at their original pickup point. Browser Back, Escape and focus restoration must work.

Keep the map visible, with a larger edge-to-edge map on mobile and «Рядом со мной» on the map. With the current small store list, omit address search and map visibility controls. Make whole address rows selectable, with a clear circular selection indicator and outline; do not repeat «Выбрана» or «Текущая точка». Show an intake hint only for unavailable points. Prioritize the address, verified landmark and actual intake reason. Put hours, entrance details and Yandex directions under **«О точке и маршрут»**. Do not overload location selection with preparation estimates or operational filters. **«Рядом со мной»** requests location only after a gesture, sorts approximate straight-line distances locally and selects the nearest published, non-archived point with verified coordinates. Preview this selection on the map and retain explicit «Перейти к меню» confirmation. Never store guest coordinates. Do not invent walking times or infer that a point is on someone's route.

On mobile, use one vertical scroll area: the page itself, or the full-screen dialog. Never nest a separately scrolling address list or trap swipes over the map. Touch maps start as scroll-through previews with tappable pins; **«Двигать карту»** explicitly enables map gestures and **«Готово»** restores page scrolling. Keep the close action reachable and support short viewports when the keyboard is open.

The free initial map uses lazy-loaded Leaflet and OpenStreetMap raster tiles, with visible attribution. Selection must work through the list when tiles fail. Keep map-provider use out of kitchen monitoring and normal menu loads. Locations without verified coordinates remain in the list without an invented pin.

Keep the selected address prominent through catalogue, basket and checkout. Switching stores preserves separate baskets without transferring products. Clear stale store data and abort obsolete requests.

Food cards use two columns on phones. Desktop can show a larger grid with a sticky basket. Search and category navigation must remain easy to reach for longer menus.

Product details show nutrition only when supplied, with an explicit per-100-g, per-100-ml or per-portion basis; unknown values remain unknown. Preserve modifier group names and required/min/max selection rules. The catalogue's add/plus action opens details for any product with options, including optional toppings and repeat additions; products without options add directly. Basket quantity controls still adjust the chosen variant. Single required choices use radio controls; optional/multiple choices use checkboxes. The backend validates the same rules without changing accepted checkout retries.

### Product details and basket

Product details show the image, portion, price, optional extras, quantity and exact total. Expandable composition must not hide important uncertainty. Use a labelled dialog/sheet, reachable primary action, Escape handling and focus restoration.

Variants are identified by product plus selected option IDs. Different variants have independent quantities. Limits match the API: 20 units per variant, 50 total units, 30 lines.

The mobile basket opens from a fixed summary bar; desktop uses a visible summary. Leave safe-area/content padding so fixed controls never cover actions. Customers can reduce/remove items while intake is stopped.

### Checkout and consent

Group checkout into pickup, optional customer information and payment at collection. Guest name/comment are optional. Consent is separate, initially unchecked and unnecessary for number-only collection.

If text needs consent, explain the missing action; do not silently discard it. Warn against health/payment/other people's personal information in preparation comments. Link policy/consent at collection points and in the footer.

Submitting freezes the exact payload, store, document versions and retry key. Visual work must not alter retry behaviour after ambiguous failures.

### Tracking and history

Tracking uses a private link, shows actual statuses, the current estimate, pickup location and honest late/cancelled/completed states. A number alone never opens a receipt.

`/orders` is the dedicated browser-history page. The catalogue shows only its shortcut/count, not an expanding list. Preserve every valid saved link, unavailable/expired entries and complete legacy-history migration. Never reintroduce a five-link limit.

Current customer tracking has **no sound or vibration**. Background push/SMS is not implemented. Do not add notification promises to screenshots or copy.

## Kitchen

Use the actual CSS viewport/display scaling on the Teclast, not physical pixels. At 1100+ CSS pixels show three independently scrolling lanes with sticky counts; at 800–1099 keep new orders beside a preparation/ready pane; below 800 use one queue with status filters. Use 56px primary targets and approximately 18px operational text. Keep address, intake, connection and monitoring visible. Quantities, toppings/portions, comments and ETA precede the primary action. Custom ETA and destructive actions use accessible sheets; polling must preserve scroll/focus.

Kitchen navigation uses one top dropdown for **Заказы / Меню / Настройки** on every viewport. Keep one pickup address and the actionable new-order count in that top bar. Put account actions, pause controls and sound checks in the labelled controls menu; retain visible intake, connection and sound state. Do not add duplicate counters or fixed bottom navigation. Tablet queues measure the remaining viewport height rather than reserving a fixed header allowance.

Orders show status, number, purchased items, permitted personal fields, ETA and total before actions. Queue counters filter status, and overdue/new-order notices remain visible.

| Interaction | Behaviour |
| --- | --- |
| Order ETA presets | Save immediately and announce success/error |
| Custom ETA | Explicit apply, 1–120 minutes |
| Settings presets/schedule copy | Change draft only; explicit save |
| Availability | Show changed stock only after API success |
| Cancellation suggestion | Prefill reason only; explicit cancel confirmation |
| Product deletion | Management permission, explicit destructive confirmation |
| Pause/resume | Narrow operational update; cannot override owner stop |

Browser kitchen sound defaults on per visit and uses the login gesture to unlock audio before asynchronous authentication completes. Alerts repeat while any confirmed/last-known order is new. Distinguish active, explicitly stopped and browser-blocked/loading states. Stopping monitoring leaves a persistent warning and never saves a permanent silent preference. Inside Android, native audio is the sole engine; entering an authenticated shared kitchen starts monitoring once permissions and the initial speaker check are satisfied. A deliberate stop remains effective for that visit. Neither UI claims guaranteed audible delivery; volume, power, network and real-device checks remain necessary.

## Owner workspace

Main destinations remain **Обзор, Точки, Доступ, Аналитика**. Privacy is secondary, business-wide administration.

Use the shared layout: 232px sidebar at 1024px and above; four fixed bottom destinations below. The mobile labelled account menu contains privacy, password change and logout.

Routes and `store_id` selection must survive direct links, refresh and Back/Forward. Invalid selections return to all stores with an explanation. Store filtering scopes kitchen access controls to the selected point. Device approval applies across the business.

Overview order:

1. Actionable intake/privacy/overdue issues.
2. Live store queues and kitchen links.
3. Today's Moscow-date figures.
4. Five recent cancellations and five recent activity entries.

Show all relevant blockers; an ordinary scheduled closure is informational. Lifting an owner stop must not imply that a pause or missing privacy publication disappeared.

Store/access screens use compact desktop rows and readable phone cards. Access contains shared kitchen logins and device controls only: no employee names, phone/email forms, role selectors or membership editor. Keep explicit saves, password confirmation, one-time password acknowledgement and device pairing-code checks. New stores start unpublished with the shared catalogue unavailable locally; do not offer menu copying.

Analytics separates metrics, order history and activity through URL-backed views. Label dates, units, axes, sample counts and missing timing data. Include zero-order days and an accessible table. Never label completed-order value as verified revenue.

Privacy separates documents, requests and retention. Distinguish unsaved edits, saved draft and immutable published versions. Keep verification, reauthentication and cleanup activation explicit.

## Accessibility and failure handling

Use native labelled controls/dialogs, visible focus, at least 44px primary touch targets, readable text inputs and safe-area spacing. Icons supplement text.

On a scope/account change, cancel obsolete requests and hide mismatched data immediately. A same-scope refresh failure may retain results only with an explicit stale state/timestamp; it must not appear as zero.

Keep form drafts through errors and password confirmation. Warn before abandoning edits. Resume a sensitive action once with its original target/payload.

Route/root error recovery must work without auth/menu providers and must never expose raw stack traces, clear browser storage or resubmit an order.

## Review checklist

Inspect at 320, 390, 768 and 1440px, including real screenshots:

- No horizontal overflow or content hidden behind fixed navigation.
- Cyrillic/ruble font loading and readable product names/prices.
- Keyboard access, dialog focus restoration and labelled errors.
- Checkout submission/retry state and independent store baskets.
- Immediate order controls versus unsaved settings drafts.
- Owner filters, shared account/device access, report labels and privacy safeguards.

Chromium screenshots do not establish physical-phone Safari behaviour or a complete accessibility audit. See the [testing guide](TEST_RESULTS.md).
