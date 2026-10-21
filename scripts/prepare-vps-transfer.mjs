// Public content only. Produces a reviewed fresh-install transfer, never connects to a database.
import { createHash } from 'node:crypto';
import { mkdir, readFile, writeFile } from 'node:fs/promises';
import { fileURLToPath, pathToFileURL } from 'node:url';
import { isDeepStrictEqual } from 'node:util';

const root = new URL('../', import.meta.url);
const productKeys = [
  'name',
  'description',
  'price',
  'image',
  'weight',
  'category',
  'sort_order',
  'ingredients',
  'allergens',
  'options',
  'nutrition',
  'option_groups',
];
const settingKeys = [
  'paused',
  'prep_minutes',
  'pause_message',
  'shop_name',
  'address',
  'city',
  'phone',
  'hours_note',
  'map_url',
  'opening_hours',
  'schedule_enabled',
  'demo_mode',
  'latitude',
  'longitude',
  'landmark',
  'entrance',
];
const pick = (value, keys) =>
  Object.fromEntries(
    keys.map((key) => {
      if (!Object.hasOwn(value, key)) throw new Error(`Missing public field: ${key}`);
      return [key, structuredClone(value[key])];
    }),
  );
const digest = (text) => createHash('sha256').update(text).digest('hex');
const encode = (value) => Buffer.from(JSON.stringify(value)).toString('base64');

export function prepareTransfer(origin, menus, reference) {
  const url = new URL(origin);
  if (
    url.protocol !== 'https:' ||
    url.username ||
    url.password ||
    url.pathname !== '/' ||
    url.search ||
    url.hash
  )
    throw new Error('Use an HTTPS source origin without credentials, path or query.');
  if (
    !Array.isArray(menus) ||
    !menus.length ||
    menus.length > 10 ||
    reference.products.length !== 23
  )
    throw new Error('Expected published stores and the approved 23-item poster reference.');
  const slugs = new Set();
  let products;
  const stores = menus.map((menu) => {
    const slug = menu.store?.slug;
    if (
      !/^[a-z0-9][a-z0-9-]{2,59}$/.test(slug ?? '') ||
      slugs.has(slug) ||
      !menu.store.published ||
      menu.store.archived
    )
      throw new Error('Invalid, duplicate or unpublished source store.');
    slugs.add(slug);
    if (menu.settings?.demo_mode !== false || menu.products?.length !== 23)
      throw new Error(`${slug}: expected the reviewed live menu, not demonstration fixtures.`);
    const settings = pick(menu.settings, settingKeys);
    const local = reference.products.map((expected) => {
      const matches = menu.products.filter(
        (p) => p.name === expected.name && p.image === expected.image,
      );
      if (matches.length !== 1)
        throw new Error(`${slug}: ambiguous or missing poster identity: ${expected.name}`);
      const p = matches[0];
      if (p.topping_id || p.options.some((o) => o.topping_id))
        throw new Error(
          'Canonical toppings need an authenticated catalogue export; this public transfer cannot reconstruct them.',
        );
      if (typeof p.available !== 'boolean') throw new Error('Missing local availability.');
      const content = pick(p, productKeys);
      content.options = content.options.map(({ available: _availability, ...option }) => option);
      return {
        source_id: expected.source_id,
        ...content,
        available: p.available,
        local_options: p.options,
      };
    });
    const content = local.map(({ available: _availability, local_options: _options, ...p }) => p);
    if (products && !isDeepStrictEqual(products, content))
      throw new Error(
        'Store menu content differs. Review the central catalogue before transferring.',
      );
    products = content;
    return {
      slug,
      settings,
      stock: local.map((p) => ({
        source_id: p.source_id,
        available: p.available,
        options: p.local_options,
      })),
    };
  });
  if (!slugs.has('belorusskaya-4'))
    throw new Error('The original belorusskaya-4 store must be included.');
  const snapshot = { format: 'public-vps-transfer-v1', source: url.origin, products, stores };
  const manifest = { source: reference.source, products };
  const manifestText = JSON.stringify(manifest, null, 2) + '\n';
  return {
    snapshot,
    manifestText,
    hash: digest(JSON.stringify(snapshot)),
    manifestHash: digest(manifestText),
  };
}

export function transferSql({ snapshot, hash, manifestHash }) {
  const settingsSource = 'public-vps-transfer-v1:settings';
  const stockSource = 'public-vps-transfer-v1:stock';
  const common = `
  PERFORM pg_advisory_xact_lock(184017);
  LOCK TABLE stores, settings, products, menu_products IN SHARE ROW EXCLUSIVE MODE;
  LOCK TABLE orders IN SHARE MODE;
`;
  const guard = (source) => `
  IF EXISTS(SELECT 1 FROM menu_import_runs WHERE source='${source}' AND snapshot_hash='${hash}') THEN
    RAISE NOTICE 'Identical transfer already applied; no changes made'; RETURN;
  END IF;
  IF EXISTS(SELECT 1 FROM menu_import_runs WHERE source='${source}') THEN
    RAISE EXCEPTION 'A different transfer was already applied; review instead of overwriting';
  END IF;
  IF EXISTS(SELECT 1 FROM orders) THEN RAISE EXCEPTION 'Fresh-install transfer refuses databases containing orders'; END IF;
`;
  const settings = `DO $transfer$
DECLARE
  data jsonb := convert_from(decode('${encode(snapshot)}','base64'),'UTF8')::jsonb;
  entry jsonb; target_id bigint;
BEGIN
${common}${guard(settingsSource)}
  IF (SELECT count(*) FROM stores)<>1 OR NOT EXISTS(SELECT 1 FROM stores WHERE id=1 AND slug='belorusskaya-4' AND NOT archived AND NOT owner_stopped)
    OR EXISTS(SELECT 1 FROM menu_import_runs) OR (SELECT count(*) FROM menu_products)<>3
    OR EXISTS(SELECT 1 FROM menu_toppings)
    OR EXISTS(SELECT 1 FROM privacy_settings WHERE current_version IS NOT NULL OR retention_enabled)
    OR EXISTS(SELECT 1 FROM settings WHERE id=1 AND
      (shop_name<>'Шаверма на районе' OR address<>'Белорусская, 4' OR city<>'Санкт-Петербург'
       OR phone<>'' OR prep_minutes<>15 OR paused OR NOT demo_mode OR schedule_enabled
       OR opening_hours<>'[]'::jsonb OR map_url<>'' OR hours_note<>'' OR latitude IS NOT NULL OR longitude IS NOT NULL
       OR landmark<>'' OR entrance<>'' OR pause_message<>'Приём заказов временно приостановлен. Попробуйте чуть позже.')) THEN
    RAISE EXCEPTION 'Target is not an untouched fresh installation; review existing settings/catalogue first';
  END IF;
  FOR entry IN SELECT value FROM jsonb_array_elements(data->'stores') LOOP
    INSERT INTO stores(slug,published) VALUES(entry->>'slug',false) ON CONFLICT(slug) DO NOTHING;
    SELECT id INTO STRICT target_id FROM stores WHERE slug=entry->>'slug';
    INSERT INTO settings(id) VALUES(target_id) ON CONFLICT(id) DO NOTHING;
    UPDATE settings s SET paused=v.paused,prep_minutes=v.prep_minutes,pause_message=v.pause_message,
      shop_name=v.shop_name,address=v.address,city=v.city,phone=v.phone,hours_note=v.hours_note,map_url=v.map_url,
      opening_hours=v.opening_hours,schedule_enabled=v.schedule_enabled,demo_mode=v.demo_mode,
      latitude=v.latitude,longitude=v.longitude,landmark=v.landmark,entrance=v.entrance
      FROM jsonb_populate_record(NULL::settings,entry->'settings') v WHERE s.id=target_id;
    UPDATE stores SET published=false WHERE id=target_id;
    INSERT INTO audit_events(staff_name,store_id,action,resource)
      VALUES('vps-setup',target_id,'store.import.public','${hash}');
  END LOOP;
  INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES(1,'${settingsSource}','${hash}');
  RAISE NOTICE 'Prepared % stores, all unpublished',jsonb_array_length(data->'stores');
END $transfer$;`;

  const stock = `DO $transfer$
DECLARE
  data jsonb := convert_from(decode('${encode(snapshot)}','base64'),'UTF8')::jsonb;
  entry jsonb; item jsonb; expected jsonb; actual jsonb; target_id bigint; product_id bigint;
BEGIN
${common}${guard(stockSource)}
  IF NOT EXISTS(SELECT 1 FROM menu_import_runs WHERE source='${settingsSource}' AND snapshot_hash='${hash}')
    OR NOT EXISTS(SELECT 1 FROM menu_import_runs WHERE source='owner-menu-poster:2026-10-18:catalog:poster' AND snapshot_hash='${manifestHash}') THEN
    RAISE EXCEPTION 'Apply the matching store settings and reviewed poster import first';
  END IF;
  IF EXISTS(SELECT 1 FROM stores WHERE published OR archived OR owner_stopped)
    OR (SELECT count(*) FROM stores)<>jsonb_array_length(data->'stores')
    OR (SELECT count(*) FROM menu_products)<>23 OR EXISTS(SELECT 1 FROM menu_toppings) THEN
    RAISE EXCEPTION 'Target changed after setup; review before applying availability';
  END IF;
  FOR entry IN SELECT value FROM jsonb_array_elements(data->'stores') LOOP
    SELECT id INTO STRICT target_id FROM stores WHERE slug=entry->>'slug';
    IF (SELECT count(*) FROM products WHERE store_id=target_id)<>23 THEN RAISE EXCEPTION 'Incomplete store menu'; END IF;
    FOR item IN SELECT value FROM jsonb_array_elements(entry->'stock') LOOP
      SELECT p.id,m.content-'id'-'available' INTO STRICT product_id,actual
        FROM menu_product_sources b JOIN products p ON p.id=b.product_id AND p.store_id=b.store_id
        JOIN menu_products m ON m.id=p.catalog_product_id
        WHERE b.store_id=target_id AND b.source='owner-menu-poster:2026-10-18' AND b.external_id=item->>'source_id';
      SELECT value-'source_id' INTO STRICT expected FROM jsonb_array_elements(data->'products') WHERE value->>'source_id'=item->>'source_id';
      IF actual IS DISTINCT FROM expected THEN RAISE EXCEPTION 'Menu content changed after import'; END IF;
      UPDATE products SET available=(item->>'available')::boolean,options=item->'options' WHERE id=product_id AND store_id=target_id;
    END LOOP;
    INSERT INTO audit_events(staff_name,store_id,action,resource)
      VALUES('vps-setup',target_id,'availability.import.public','${hash}');
  END LOOP;
  INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES(1,'${stockSource}','${hash}');
  RAISE NOTICE 'Availability transferred; stores remain unpublished';
END $transfer$;`;
  const wrap = (sql, apply) =>
    `-- Generated fresh-install content transfer; no orders, accounts, credentials or documents.\n\\set ON_ERROR_STOP on\nBEGIN;\nSET LOCAL lock_timeout='5s';\nSET LOCAL statement_timeout='30s';\n${sql}\n${apply ? 'COMMIT' : 'ROLLBACK'};\n`;
  return {
    settingsPreview: wrap(settings, false),
    settingsApply: wrap(settings, true),
    stockPreview: wrap(stock, false),
    stockApply: wrap(stock, true),
  };
}

async function main() {
  const origin = process.argv[2];
  if (!origin)
    throw new Error('Usage: node scripts/prepare-vps-transfer.mjs https://source.example');
  const source = new URL(origin);
  if (
    source.protocol !== 'https:' ||
    source.username ||
    source.password ||
    source.pathname !== '/' ||
    source.search ||
    source.hash
  )
    throw new Error('Supply a bare HTTPS origin.');
  async function get(path) {
    const response = await fetch(new URL(path, source), {
      redirect: 'error',
      signal: AbortSignal.timeout(30000),
    });
    if (!response.ok) throw new Error(`Public source request failed: HTTP ${response.status}`);
    const body = await response.text();
    if (body.length > 2 * 1024 * 1024) throw new Error('Public source payload too large.');
    return JSON.parse(body);
  }
  const stores = await get('/api/stores');
  if (!Array.isArray(stores) || !stores.length || stores.length > 10)
    throw new Error('Unexpected public store list.');
  const menus = [];
  for (const store of stores)
    menus.push(await get(`/api/stores/${encodeURIComponent(store.slug)}/menu`));
  const reference = JSON.parse(await readFile(new URL('config/menu-pickup.json', root), 'utf8'));
  const prepared = prepareTransfer(source.origin, menus, reference);
  for (const p of reference.products) {
    const photo = await readFile(new URL(`public${p.image}`, root));
    if (p.image_sha256 && digest(photo) !== p.image_sha256)
      throw new Error(`Photo checksum mismatch: ${p.name}`);
  }
  const output = new URL(`artifacts/vps-transfer/${prepared.hash.slice(0, 12)}/`, root);
  await mkdir(output, { recursive: true });
  const sql = transferSql(prepared);
  const files = {
    'snapshot.json': JSON.stringify(prepared.snapshot, null, 2) + '\n',
    'menu.json': prepared.manifestText,
    'stores.preview.sql': sql.settingsPreview,
    'stores.apply.sql': sql.settingsApply,
    'stock.preview.sql': sql.stockPreview,
    'stock.apply.sql': sql.stockApply,
    'review.txt':
      prepared.snapshot.stores
        .map(
          (s) =>
            `${s.slug}: ${s.settings.address}; ${s.settings.prep_minutes} min; ${s.stock.filter((p) => p.available).length}/23 available`,
        )
        .join('\n') +
      '\nAll target stores remain unpublished. Prices copied exactly; billing not activated.\n',
  };
  for (const [name, contents] of Object.entries(files))
    await writeFile(new URL(name, output), contents);
  console.log(
    `Prepared ${prepared.snapshot.stores.length} published stores and 23 central menu items in ${fileURLToPath(output)}.`,
  );
  console.log('Review files before applying. No source or target database was changed.');
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href)
  main().catch((error) => {
    console.error(error.message);
    process.exitCode = 1;
  });
