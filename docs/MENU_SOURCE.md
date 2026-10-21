# Menu source, import and transfer

The repository contains a reviewed initial catalogue; the running database contains the shop's current menu. They are different sources with different purposes.

## Current business-wide catalogue

The owner's printed menu is the approved live item list: [config/menu-pickup.json](../config/menu-pickup.json), with **20 dishes and three drink entries**. It has one **Клаб-сэндвич** with a required chicken/egg choice, one **Кесадилья**, the nine printed extras and the poster's prices. Soups use the stated 300 ml portion. Matching Eats photos/compositions are retained; drink brands, portions and recipes remain unspecified. The 21-item Eats file below is source material, not a second live menu.

To reconcile an existing migrated business to this exact list, use the explicit replacement mode. It removes unlisted dishes and duplicate versions across all stores, clears resolved review flags, retains a matching local offer/stock state where possible, and preserves receipts/retries. It does **not** deploy or run automatically. Preview first and back up before applying:

```powershell
docker compose -f compose.yaml -f compose.vite.yaml -f compose.privacy.yaml cp config/menu-pickup.json api:/tmp/pickup-menu.json
docker compose -f compose.yaml -f compose.vite.yaml -f compose.privacy.yaml exec -T api catalog-import -store 1 -file /tmp/pickup-menu.json -mode poster
docker compose -f compose.yaml -f compose.vite.yaml -f compose.privacy.yaml exec -T api catalog-import -store 1 -file /tmp/pickup-menu.json -mode poster -apply
```

For a hosted target, with its `DATABASE_URL` set securely, run from `backend/`: `go run ./cmd/catalog-import -store 1 -file ../config/menu-pickup.json -mode poster`, then repeat with `-apply` after review and backup. Identical repeated replacements are no-ops. Full historical Eats imports are refused once the poster is adopted, preventing old versions from returning. New drinks start unavailable until enabled locally; no standalone topping prices/portions are inferred from extra prices.

After migration `011_business_catalog.sql`, owners manage **Общее меню** at `/owner/menu`. Prices, content and topping assignments are shared across stores; kitchens manage local **Стоп-лист** availability only. Existing store product IDs and purchased snapshots remain intact. New offers start unavailable at every store. The initial migration retains conflicting old versions for review; the explicit poster reconciliation above resolves those conflicts and removes unlisted versions. The menu-copy action is retired.

The following Eats import instructions describe the earlier source-import stage, before adoption of the poster. For the current approved list, use `-mode poster` above. The Go importer matches source identities in an explicitly selected store and updates the business catalogue transactionally. Preview performs the same checks and rolls back; `-apply` commits. Identical applied snapshots are no-ops and preserve subsequent owner edits. Photos must be deployed separately.

For the **local Docker API**, from the repository root (include your usual Compose overrides):

```powershell
docker compose -f compose.yaml -f compose.vite.yaml -f compose.privacy.yaml cp config/menu-yandex-eats.json api:/tmp/reviewed-menu.json
docker compose -f compose.yaml -f compose.vite.yaml -f compose.privacy.yaml exec -T api catalog-import -store 1 -file /tmp/reviewed-menu.json
# After reviewing the preview and backing up:
docker compose -f compose.yaml -f compose.vite.yaml -f compose.privacy.yaml exec -T api catalog-import -store 1 -file /tmp/reviewed-menu.json -apply
```

For a hosted database, run from `backend/` with `DATABASE_URL` explicitly set to the intended target in your terminal (never paste it into chat):

```powershell
go run ./cmd/catalog-import -store 1 -file ../config/menu-yandex-eats.json
go run ./cmd/catalog-import -store 1 -file ../config/menu-yandex-eats.json -apply
```

Apply migrations through `cmd/migrate` first, with traffic blocked during the upgrade. That command also initializes store offers from migrated masters; running raw migration SQL alone is insufficient. No import or production mutation happens automatically on a push.

The SQL helpers below are **legacy, pre-011 tools**. Current generated SQL refuses a database with the central catalogue, preventing store-only changes from diverging from its masters. Use the owner editor or `catalog-import` instead.

## Yandex Eats menu (18 October 2026)

[config/menu-yandex-eats.json](../config/menu-yandex-eats.json) contains 21 dishes, 21 locally hosted photos, four product categories, 19 nutrition panels and four modifier groups from the supplied Белорусская ул., 4 listing. The dynamic “Выбор пользователей” section is deduplicated. Nutrition uses the source's explicit **per 100 g** basis. Composition lists contain only ingredients explicitly named in each source description; these are not complete recipes or verified allergen declarations. Generic vegetables and unnamed sauces stay unspecified. Allergen fields remain for the shop to confirm. No standalone topping portions/prices were supplied. These options remain independent from the canonical standalone topping catalogue.

Descriptions/photos/nutrition/options come from Yandex Eats; **dish and topping prices follow the owner's printed pickup-menu poster supplied on 18 October 2026**. The 380 ₽ club-sandwich price applies to both egg/chicken variants; the 420 ₽ quesadilla price applies to the current pepperoni dish and the unavailable old generic dish. Drinks shown on the poster are not added by this import. Unlisted free sauces, jalapeños and red onion keep their existing zero surcharge. Availability of matched products, shop settings, unrelated products/options and historical receipts are preserved. Seventeen explicit legacy-image matches retain product IDs. The old generic Кесадилья and Клаб-сэндвич remain unavailable; the new pepperoni/egg/chicken dishes have separate identities. Identical repeated imports are no-ops, preserving subsequent staff edits. This is an explicit snapshot import, not live synchronization.

From the repository root, generate SQL for the **intended target store** (example: store 1):

```powershell
docker compose -f compose.yaml -f compose.tools.yaml run --rm --no-deps -e STORE_ID=1 frontend-tools node scripts/prepare-yandex-menu-import.mjs
```

The command verifies every bundled photo and writes ignored `artifacts/import-yandex-menu.sql`; it does not connect to a database. Back up and rehearse first. Apply application migrations, including `010_menu_details.sql`, before running the generated SQL. Deploy matching frontend/backend and the bundled `public/images/menu/yandex-eats/` assets before exposing the imported menu. The SQL is a single transaction-compatible `DO` statement suitable for the target database's SQL editor or `psql -v ON_ERROR_STOP=1 -f ...`.

For an explicitly selected local Docker database only:

```powershell
docker compose -f compose.yaml cp artifacts/import-yandex-menu.sql db:/tmp/import-yandex-menu.sql
docker compose -f compose.yaml exec -T db psql -v ON_ERROR_STOP=1 -U shawarma -d shawarma -f /tmp/import-yandex-menu.sql
```

For Netlify/Neon, follow [the release and migration sequence](DEPLOYMENT.md#safe-upgrade-sequence) and run the reviewed SQL against the intended direct database connection. No imported documents, accounts, privacy settings or orders are transferred. Subsequent content edits belong in the selected store's menu editor; amend/review the manifest deliberately for a new snapshot.

If the 21 dishes are already imported, update prices without replacing other menu content:

```powershell
docker compose -f compose.yaml -f compose.tools.yaml run --rm --no-deps -e STORE_ID=1 frontend-tools node scripts/prepare-yandex-menu-import.mjs --prices-only
```

Review and apply `artifacts/import-yandex-prices.sql` to that store's database. It updates dish prices and matching existing option surcharges, retains option IDs/availability/rules, and updates the two retained old dishes' displayed prices. A missing/ambiguous dish aborts the transaction. Repeating an identical price update is a no-op; full imports and price updates have separate replay records.

To fill missing compositions on an already imported menu without changing prices or other content:

```powershell
docker compose -f compose.yaml -f compose.tools.yaml run --rm --no-deps -e STORE_ID=1 frontend-tools node scripts/prepare-yandex-menu-import.mjs --ingredients-only
```

Review and apply `artifacts/import-yandex-ingredients.sql` to the intended database. It fills only blank composition fields, preserves staff-written compositions and allergens, and refuses missing or ambiguous source matches. It has its own replay record; repeating it preserves later staff edits. Full imports also fill blank compositions while retaining existing nonempty ones. No new schema migration is needed beyond `010_menu_details.sql`.

## Original Maps snapshot (10 October 2026)

| Fact | Value |
| --- | --- |
| Snapshot date | 10 October 2026 |
| Listing | [Yandex Maps organization 223602659821](https://yandex.ru/maps/org/ya_lyublyu_shavermu/223602659821/menu/) |
| Listing brand/address | Я@Ша, Белорусская ул., 4, Санкт-Петербург |
| Manifest | [config/menu.json](../config/menu.json) |
| Products | 19: 11 shawarma, 2 soups, 6 other fast-food items |
| Photographs | Local JPEG files under `public/images/menu/` |
| Pricing | Dated integer-ruble snapshot; no live Yandex synchronization |

The bundled [shop configuration](../config/shop.json) retains the initial name Я люблю шаверму and daily 09:00–22:00. Staff may have changed the brand, hours, phone or stock; **do not overwrite current database settings from these notes**.

Full ingredient/allergen descriptions and priced extras were not supplied by the listing. Keep unknown fields empty until the shop confirms them. “Веган” is a source product name, not an independent certification.

Photo URLs, exact checksums, portions and original/display names are recorded in the manifest. [Photo credits](../public/images/CREDITS.md) preserve provenance and rights information. The photos are not claimed to be CC0.

## Choose the right operation

For the trial, the owner-supplied current menu determines prices/portions; [this supplied Yandex Eats listing](https://eda.yandex.ru/r/a_sa_restaurant?placeSlug=shaverma_8c72f) is the proposed composition/photo/additive reference. It is not automatically imported or an approval of price differences. Compare exact identities and discrepancies in an ignored review artifact before applying anything; preserve confirmed product/legacy option IDs and all historical receipts. Yandex may require a browser/CAPTCHA, so unavailable fields stay unknown. Use the canonical topping editor for explicit dish assignments and separate extra/standalone prices; do not silently convert old options by matching names.

The dated snapshot helper refuses matches against canonical standalone topping offers, so it cannot silently overwrite their independent catalogue fields. Upgrade the schema before using current import tooling. It is not an importer for the new owner menu.

| Need | Tool | Source/target behaviour |
| --- | --- | --- |
| Reviewed 21-item Eats menu | `prepare-yandex-menu-import.mjs` | Bundled menu/details/photos → repeatable SQL for explicit `STORE_ID` |
| Initial 19-item catalogue | `prepare-menu-import.mjs` | Manifest → reviewed SQL for explicit `STORE_ID` |
| Fresh VPS: current published menu/settings | `prepare-vps-transfer.mjs` + `catalog-import -mode poster` | Reviewed 23-item public snapshot; staged settings/menu/stock, all target stores unpublished |
| Copy the original 19-item catalogue/settings to an old environment | `prepare-shop-transfer.mjs` | Legacy pre-011 snapshot only; refuses the central catalogue |
| Ongoing local operations | Kitchen Стоп-лист/Settings | Availability and permitted operations at the selected store |
| Edit all stores | Owner **Общее меню** | Shared content/prices with independent local availability; copying is retired |
| Restore orders/accounts and all database data | Backup/restore procedure | Not a catalogue import |

Preparation scripts do not write to a database. Running their generated SQL does.

## Import the bundled catalogue

Start/configure the app first. Choose the intended store ID explicitly. The example targets original store 1. Back up before changing an existing database.

From the root:

```powershell
docker compose -f compose.yaml --profile operations run --rm backups --once
docker compose -f compose.yaml -f compose.tools.yaml run --rm --no-deps -e STORE_ID=1 frontend-tools node scripts/prepare-menu-import.mjs
```

This verifies all local photo checksums and writes ignored `artifacts/import-menu.sql`. Review the SQL and manifest before applying:

```powershell
docker compose -f compose.yaml cp artifacts/import-menu.sql db:/tmp/import-menu.sql
docker compose -f compose.yaml exec -T db psql -v ON_ERROR_STOP=1 -U shawarma -d shawarma -f /tmp/import-menu.sql
docker compose -f compose.yaml --profile operations run --rm backups --once
```

In Vite mode, included public assets are served directly. With nginx, rebuild the frontend if the deployed image does not yet include those assets. Do not drop the Vite override from a start/rebuild command accidentally.

### What the import changes

- Matches earlier imports by local image path and retains matching product IDs.
- Updates manifest-owned names, prices, portions, categories and ordering.
- Preserves existing availability, descriptions, ingredients/allergens and options.
- Adds missing products with new IDs.
- Removes only the three completely untouched bootstrap demo fixtures.
- Turns demo mode off, records the source map link and an import activity event.
- Preserves other settings, unrelated products and historical receipts.

Duplicate matches abort the transaction. Changing image paths changes matching semantics; review such a change rather than treating import as continuous synchronization.

`--download-photos` is an optional refresh from recorded CDN URLs. It refuses changed checksums; review changed source material before accepting it. Ordinary setup already has the bundled assets and needs no download.

Do not modify applied migrations to seed a running shop.

## Transfer current public settings and menu

For a **fresh migrated VPS**, export published pickup points from the chosen HTTPS demonstration site:

```text
node scripts/prepare-vps-transfer.mjs https://source.example
```

The helper reads only public store/menu endpoints and verifies the bundled photos. It writes a content-addressed directory under ignored `artifacts/vps-transfer/`: a review summary, sanitized snapshot, a current `menu.json`, and separate preview/apply SQL for settings and availability. It neither authenticates to the source nor connects to a database. Prices, nutrition, modifier rules and local availability come from the chosen running source; item identities must match the approved 23-item poster. Different content across stores aborts preparation. Canonical toppings cannot be reconstructed from public menus; the helper refuses linked/standalone toppings instead of flattening them. Unpublished/archived stores are not exported.

Review the files and back up the fresh target. Transfer this one directory to the VPS. Using the `dc` function from [VPS setup](DEPLOYMENT.md#ubuntu-vps-fresh-installation), from `/opt/yasha/app`:

```bash
transfer_dir=artifacts/vps-transfer/REPLACE_WITH_REVIEWED_DIRECTORY
dc run --rm --no-deps backups --once

# Preview settings; ROLLBACK leaves the target unchanged.
dc exec -T db psql -X -U shawarma -d shawarma -v ON_ERROR_STOP=1 < "$transfer_dir/stores.preview.sql"
# Apply only the reviewed settings; every imported point is unpublished.
dc exec -T db psql -X -U shawarma -d shawarma -v ON_ERROR_STOP=1 < "$transfer_dir/stores.apply.sql"

# Use the application importer for shared content and store-offer creation.
dc cp "$transfer_dir/menu.json" api:/tmp/vps-menu.json
dc exec -T api catalog-import -store 1 -mode poster -file /tmp/vps-menu.json
dc exec -T api catalog-import -store 1 -mode poster -file /tmp/vps-menu.json -apply

# Restore the reviewed per-store product/option stock, after checking content.
dc exec -T db psql -X -U shawarma -d shawarma -v ON_ERROR_STOP=1 < "$transfer_dir/stock.preview.sql"
dc exec -T db psql -X -U shawarma -d shawarma -v ON_ERROR_STOP=1 < "$transfer_dir/stock.apply.sql"
```

Stop on any error. These are separate transactions, so keep traffic blocked and finish all stages before acceptance. Settings refuse a target with orders, previous imports or edited seed settings; stock verifies the matching applied manifest and unchanged master content. Identical applied stages are no-ops and preserve later edits. Do not bypass guards to reuse this fresh-install tool on an operational business. The process preserves the new owner account and transfers no source accounts, sessions, orders, legal documents, consent evidence, billing activation or Telegram secrets. Source and destination product IDs need not match because historical orders are deliberately excluded. Review/publish points and configure the remaining launch prerequisites separately.

### Legacy pre-central-catalogue transfer

The following helper is only for a pre-011 database. It deliberately refuses the current central catalogue. Do not use it for the VPS transfer above.

Use this for a fresh, migrated target that should receive current original-store public content without local orders, credentials or sessions.

```powershell
docker compose -f compose.yaml -f compose.tools.yaml run --rm --no-deps -e STORE_ID=1 frontend-tools node scripts/prepare-shop-transfer.mjs
```

The tools service uses `LOCAL_API_URL=http://web`. The script accepts only local HTTP origins and reads legacy `/api/menu`, which is anchored to **source store 1**. Here `STORE_ID` selects the generated SQL's target store; it is not a source-store selector.

Outputs:

- `artifacts/shop-transfer.json`: reviewable public snapshot.
- `artifacts/import-shop.sql`: transactional SQL suitable for a PostgreSQL/Neon SQL editor.

Review actual name, hours, stock, phone, prices/options and photos. Back up the intended target. Apply migrations there first, then run the reviewed SQL against that exact database.

The transfer preserves unrelated products/receipts, matches images, refuses conflicting target staff edits and can reapply an identical snapshot without changing IDs. It is a one-time initial-data operation, not ongoing synchronization. Future edits belong in the target kitchen.

A valid public transfer does not approve a provider for Russian real-data production; see [deployment](DEPLOYMENT.md).

## Original shop settings helper

Prefer Kitchen → Settings. `scripts/configure-shop.mjs` is a local-only fallback requiring explicit `STORE_ID`, `STAFF_USERNAME` and `STAFF_PASSWORD`. It loads `config/shop.json`, authenticates, updates the selected store and logs out.

That helper can overwrite current staff values with the original brand/hours. Do not run it automatically after importing or upgrading.

## Dated reference catalogue

Current prices/stock must be confirmed in the database and with the shop.

| Product | Portion | Snapshot price |
| --- | --- | ---: |
| Шаверма в пите | 360 г | 280 ₽ |
| Шаверма в лаваше | 420 г | 330 ₽ |
| Веган | 400 г | 220 ₽ |
| Шаверма с маринованной капустой | 430 г | 330 ₽ |
| Рыба-Фиш | 400 г | 350 ₽ |
| Шавер-Дог | 400 г | 300 ₽ |
| Шаверма по-деревенски | 490 г | 350 ₽ |
| Гавайская | 515 г | 350 ₽ |
| Сырная | 440 г | 350 ₽ |
| BBQ с беконом | 430 г | 350 ₽ |
| Шаверма на тарелке | 650 г | 400 ₽ |
| Мисо суп | 350 мл | 200 ₽ |
| Кокосовый суп | 350 мл | 300 ₽ |
| Картофель фри | 150 г | 150 ₽ |
| Мясная тарелка | 360 г | 380 ₽ |
| Кесадилья | 450 г | 380 ₽ |
| Клаб-сэндвич | 350 г | 330 ₽ |
| Фиш-н-чипс | 400 г | 380 ₽ |
| Английский завтрак | 540 г | 400 ₽ |
