// Prepares SQL only. Applying it is a separate, explicit operation against a chosen database.
import { readFile, writeFile, mkdir } from 'node:fs/promises';
import { createHash } from 'node:crypto';
import { fileURLToPath } from 'node:url';

const root = new URL('../', import.meta.url);
const digest = (bytes) => createHash('sha256').update(bytes).digest('hex');

export async function prepareYandexImport(
  storeId,
  { pricesOnly = false, ingredientsOnly = false } = {},
) {
  if (pricesOnly && ingredientsOnly) throw new Error('Choose only one partial import mode.');
  if (!Number.isSafeInteger(storeId) || storeId < 1)
    throw new Error('Set STORE_ID to the intended target store.');
  const manifest = JSON.parse(
    await readFile(new URL('config/menu-yandex-eats.json', root), 'utf8'),
  );
  if (manifest.source !== 'yandex-eats:shaverma_8c72f' || manifest.products.length !== 21)
    throw new Error('Unexpected source: review the manifest.');
  const ids = new Set();
  for (const product of manifest.products) {
    if (
      !/^\d+$/.test(product.source_id) ||
      ids.has(product.source_id) ||
      !product.name ||
      [...product.name].length > 100 ||
      [...product.description].length > 600 ||
      typeof product.ingredients !== 'string' ||
      !product.ingredients.trim() ||
      [...product.ingredients].length > 600 ||
      !Number.isInteger(product.price) ||
      product.price < 1 ||
      product.price > 1000000 ||
      !/^\/images\/menu\/yandex-eats\/\d+\.jpg$/.test(product.image) ||
      !Number.isInteger(product.sort_order) ||
      product.sort_order < 1 ||
      product.options.length > 12 ||
      product.weight.length > 40 ||
      !product.category ||
      product.category.length > 100
    )
      throw new Error('Invalid product in reviewed manifest.');
    ids.add(product.source_id);
    if (
      product.legacy_image != null &&
      !/^\/images\/menu\/[a-z0-9-]+\.jpg$/.test(product.legacy_image)
    )
      throw new Error('Invalid legacy match.');
    const options = new Set();
    for (const option of product.options) {
      if (
        !/^ye-\d+$/.test(option.id) ||
        options.has(option.id) ||
        !option.label ||
        [...option.label].length > 80 ||
        !Number.isInteger(option.price) ||
        option.price < 0 ||
        option.price > 10000
      )
        throw new Error('Invalid imported option.');
      options.add(option.id);
    }
    const assigned = new Set();
    for (const group of product.option_groups) {
      if (
        !/^ye-\d+$/.test(group.id) ||
        !group.name ||
        !Number.isInteger(group.min_selected) ||
        !Number.isInteger(group.max_selected) ||
        group.min_selected < 0 ||
        group.max_selected < group.min_selected ||
        group.max_selected > group.option_ids.length
      )
        throw new Error('Invalid option group.');
      for (const id of group.option_ids) {
        if (!options.has(id) || assigned.has(id)) throw new Error('Invalid group membership.');
        assigned.add(id);
      }
    }
    if (
      product.nutrition &&
      (product.nutrition.basis !== '100g' ||
        ['calories', 'proteins', 'fats', 'carbohydrates'].some(
          (key) =>
            product.nutrition[key] != null &&
            (!Number.isFinite(product.nutrition[key]) ||
              product.nutrition[key] < 0 ||
              product.nutrition[key] > 100000),
        ))
    )
      throw new Error('Invalid nutrition.');
    const bytes = await readFile(new URL('public' + product.image, root));
    if (digest(bytes) !== product.image_sha256 || bytes[0] !== 0xff || bytes[1] !== 0xd8)
      throw new Error('Photo checksum mismatch: ' + product.name);
  }
  const encoded = Buffer.from(JSON.stringify(manifest)).toString('base64');
  const hash = digest(JSON.stringify(manifest));
  if (pricesOnly) return preparePriceSQL(storeId, encoded, hash);
  if (ingredientsOnly) return prepareIngredientsSQL(storeId, encoded, hash);
  return `-- Reviewed Yandex Eats snapshot ${manifest.checked_on}; target STORE_ID=${storeId}.
-- Apply migration 010 and deploy the bundled photos before making these dishes available.
-- Preserves order snapshots, shop settings, existing stock and unrelated products/options.
-- Identical repeated imports are no-ops, including after later staff edits.
DO $menu_import$
DECLARE
  snapshot jsonb := convert_from(decode('${encoded}','base64'),'UTF8')::jsonb;
  m jsonb; candidate_ids bigint[]; target bigint; old_options jsonb; old_groups jsonb;
  merged_options jsonb; merged_groups jsonb; source_key text := snapshot->>'source';
BEGIN
  IF to_regclass('menu_products') IS NOT NULL THEN RAISE EXCEPTION 'Central catalogue is active: use catalog-import with preview and -apply'; END IF;
  PERFORM id FROM stores WHERE id=${storeId} AND NOT archived FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'Target store missing or archived'; END IF;
  IF EXISTS(SELECT 1 FROM menu_import_runs WHERE store_id=${storeId} AND source=source_key AND snapshot_hash='${hash}') THEN
    RAISE NOTICE 'This exact menu snapshot is already applied; no changes made'; RETURN;
  END IF;
  FOR m IN SELECT value FROM jsonb_array_elements(snapshot->'products') LOOP
    SELECT array_agg(p.id) INTO candidate_ids FROM products p WHERE p.store_id=${storeId} AND
      (p.image=m->>'image' OR (m->>'legacy_image' IS NOT NULL AND p.image=m->>'legacy_image')
       OR EXISTS(SELECT 1 FROM menu_product_sources b WHERE b.store_id=${storeId} AND b.source=source_key AND b.external_id=m->>'source_id' AND b.product_id=p.id));
    IF cardinality(candidate_ids)>1 THEN RAISE EXCEPTION 'Ambiguous product match: %', m->>'name'; END IF;
    target := candidate_ids[1];
    IF target IS NOT NULL AND EXISTS(SELECT 1 FROM products WHERE id=target AND topping_id IS NOT NULL) THEN
      RAISE EXCEPTION 'Source matches a standalone topping; review identity: %', m->>'name';
    END IF;
    IF target IS NULL THEN
      INSERT INTO products(store_id,name,description,price,image,weight,category,available,sort_order,options,nutrition,option_groups,ingredients)
      VALUES(${storeId},m->>'name',m->>'description',(m->>'price')::integer,m->>'image',m->>'weight',m->>'category',true,(m->>'sort_order')::integer,m->'options',NULLIF(m->'nutrition','null'::jsonb),m->'option_groups',m->>'ingredients') RETURNING id INTO target;
    ELSE
      SELECT options,option_groups INTO old_options,old_groups FROM products WHERE id=target AND store_id=${storeId};
      SELECT COALESCE(jsonb_agg(o),'[]'::jsonb) INTO merged_options FROM (
        SELECT o FROM jsonb_array_elements(old_options) o WHERE NOT EXISTS(SELECT 1 FROM jsonb_array_elements(m->'options') n WHERE n->>'id'=o->>'id')
        UNION ALL
        SELECT n || CASE WHEN EXISTS(SELECT 1 FROM jsonb_array_elements(old_options) o WHERE o->>'id'=n->>'id' AND o->'available'='false'::jsonb) THEN '{"available":false}'::jsonb ELSE '{}'::jsonb END
        FROM jsonb_array_elements(m->'options') n
      ) combined;
      SELECT COALESCE(jsonb_agg(g),'[]'::jsonb) INTO merged_groups FROM (
        SELECT g FROM jsonb_array_elements(old_groups) g WHERE NOT EXISTS(SELECT 1 FROM jsonb_array_elements(m->'option_groups') n WHERE n->>'id'=g->>'id')
        UNION ALL SELECT n FROM jsonb_array_elements(m->'option_groups') n
      ) combined;
      IF jsonb_array_length(merged_options)>12 OR jsonb_array_length(merged_groups)>12 THEN RAISE EXCEPTION 'Too many existing options; review merge: %', m->>'name'; END IF;
      UPDATE products SET name=m->>'name',description=m->>'description',price=(m->>'price')::integer,image=m->>'image',weight=m->>'weight',category=m->>'category',sort_order=(m->>'sort_order')::integer,
        options=merged_options,nutrition=NULLIF(m->'nutrition','null'::jsonb),option_groups=merged_groups,
        ingredients=CASE WHEN btrim(ingredients)='' THEN m->>'ingredients' ELSE ingredients END
        WHERE id=target AND store_id=${storeId};
    END IF;
    INSERT INTO menu_product_sources(store_id,source,external_id,product_id) VALUES(${storeId},source_key,m->>'source_id',target)
    ON CONFLICT(store_id,source,external_id) DO NOTHING;
  END LOOP;
  -- Explicitly reviewed ambiguous old dishes remain present, unavailable, at the end.
  FOR m IN SELECT value FROM jsonb_array_elements(snapshot->'retire') LOOP
    UPDATE products SET available=false,sort_order=10000,price=COALESCE((m->>'price')::integer,price) WHERE store_id=${storeId} AND image=m->>'image' AND name=m->>'expected_name' AND topping_id IS NULL;
  END LOOP;
  -- Remove only untouched bootstrap demo dishes, never other staff products.
  DELETE FROM products WHERE store_id=${storeId} AND id IN(1,2,3) AND ingredients='' AND allergens='' AND options='[]'::jsonb AND nutrition IS NULL AND topping_id IS NULL AND category='Шаверма' AND available=true
  AND (name,description,price,image,weight,sort_order) IN (
    ('Классическая','Курица с гриля, свежие овощи и чесночный соус в хрустящем лаваше.',290,'/images/classic.jpg','350 г',1),
    ('Острая','Курица, капуста, томаты и острый соус. Для тех, кто любит погорячее.',320,'/images/spicy.jpg','350 г',2),
    ('Сырная','Классическая шаверма с двойной порцией сыра и нежным соусом.',350,'/images/classic.jpg','380 г',3));
  INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES(${storeId},source_key,'${hash}');
  INSERT INTO audit_events(staff_name,store_id,action,resource) VALUES('reviewed-menu-import',${storeId},'menu.import',source_key||':${hash}');
  RAISE NOTICE 'Imported % dishes into store %; original receipts and store settings retained', jsonb_array_length(snapshot->'products'),${storeId};
END
$menu_import$;
`;
}

function prepareIngredientsSQL(storeId, encoded, hash) {
  return `-- Description-based composition update; target STORE_ID=${storeId}.
-- Fills blank composition fields only. Existing staff composition/allergens/prices are retained.
-- Requires migration 010 and all 21 imported source dishes. No receipt/settings changes.
DO $menu_ingredients$
DECLARE
  snapshot jsonb := convert_from(decode('${encoded}','base64'),'UTF8')::jsonb;
  source_key text := snapshot->>'source';
  run_source text := source_key||':ingredients';
  m jsonb; candidate_ids bigint[]; target bigint; changed integer := 0;
BEGIN
  IF to_regclass('menu_products') IS NOT NULL THEN RAISE EXCEPTION 'Central catalogue is active: use catalog-import with preview and -apply'; END IF;
  PERFORM id FROM stores WHERE id=${storeId} AND NOT archived FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'Target store missing or archived'; END IF;
  IF EXISTS(SELECT 1 FROM menu_import_runs WHERE store_id=${storeId} AND source=run_source AND snapshot_hash='${hash}') THEN
    RAISE NOTICE 'This exact composition update is already applied; no changes made'; RETURN;
  END IF;
  FOR m IN SELECT value FROM jsonb_array_elements(snapshot->'products') LOOP
    SELECT array_agg(p.id) INTO candidate_ids FROM products p WHERE p.store_id=${storeId} AND
      (p.image=m->>'image' OR (m->>'legacy_image' IS NOT NULL AND p.image=m->>'legacy_image')
       OR EXISTS(SELECT 1 FROM menu_product_sources b WHERE b.store_id=${storeId} AND b.source=source_key AND b.external_id=m->>'source_id' AND b.product_id=p.id));
    IF COALESCE(cardinality(candidate_ids),0)<>1 THEN RAISE EXCEPTION 'Missing or ambiguous dish; apply/review the full menu import first: %', m->>'name'; END IF;
    target := candidate_ids[1];
    IF EXISTS(SELECT 1 FROM products WHERE id=target AND topping_id IS NOT NULL) THEN RAISE EXCEPTION 'Source matches a standalone topping; review identity'; END IF;
    UPDATE products SET ingredients=m->>'ingredients' WHERE id=target AND store_id=${storeId} AND btrim(ingredients)='';
    IF FOUND THEN changed := changed + 1; END IF;
  END LOOP;
  INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES(${storeId},run_source,'${hash}');
  INSERT INTO audit_events(staff_name,store_id,action,resource) VALUES('reviewed-menu-import',${storeId},'menu.ingredients',source_key||':${hash}');
  RAISE NOTICE 'Filled % blank composition fields; existing compositions retained', changed;
END
$menu_ingredients$;
`;
}

function preparePriceSQL(storeId, encoded, hash) {
  return `-- Reviewed price update; target STORE_ID=${storeId}.
-- Requires the 21 source dishes and migration 010. No menu content/settings/receipts are replaced.
DO $menu_prices$
DECLARE
  snapshot jsonb := convert_from(decode('${encoded}','base64'),'UTF8')::jsonb;
  source_key text := snapshot->>'source';
  run_source text := source_key||':prices';
  m jsonb; candidate_ids bigint[]; target bigint;
BEGIN
  IF to_regclass('menu_products') IS NOT NULL THEN RAISE EXCEPTION 'Central catalogue is active: use catalog-import with preview and -apply'; END IF;
  PERFORM id FROM stores WHERE id=${storeId} AND NOT archived FOR UPDATE;
  IF NOT FOUND THEN RAISE EXCEPTION 'Target store missing or archived'; END IF;
  IF EXISTS(SELECT 1 FROM menu_import_runs WHERE store_id=${storeId} AND source=run_source AND snapshot_hash='${hash}') THEN
    RAISE NOTICE 'This exact price update is already applied; no changes made'; RETURN;
  END IF;
  FOR m IN SELECT value FROM jsonb_array_elements(snapshot->'products') LOOP
    SELECT array_agg(p.id) INTO candidate_ids FROM products p WHERE p.store_id=${storeId} AND
      (p.image=m->>'image' OR (m->>'legacy_image' IS NOT NULL AND p.image=m->>'legacy_image')
       OR EXISTS(SELECT 1 FROM menu_product_sources b WHERE b.store_id=${storeId} AND b.source=source_key AND b.external_id=m->>'source_id' AND b.product_id=p.id));
    IF COALESCE(cardinality(candidate_ids),0)<>1 THEN RAISE EXCEPTION 'Missing or ambiguous dish; apply/review the full menu import first: %', m->>'name'; END IF;
    target := candidate_ids[1];
    IF EXISTS(SELECT 1 FROM products WHERE id=target AND topping_id IS NOT NULL) THEN RAISE EXCEPTION 'Source matches a standalone topping; review identity'; END IF;
    UPDATE products p SET price=(m->>'price')::integer,
      options=(SELECT COALESCE(jsonb_agg(o || COALESCE(
        (SELECT jsonb_build_object('price',n->'price') FROM jsonb_array_elements(m->'options') n WHERE n->>'id'=o->>'id'),
        '{}'::jsonb) ORDER BY ordinal),'[]'::jsonb) FROM jsonb_array_elements(p.options) WITH ORDINALITY existing(o,ordinal))
      WHERE p.id=target AND p.store_id=${storeId};
  END LOOP;
  FOR m IN SELECT value FROM jsonb_array_elements(snapshot->'retire') LOOP
    IF m ? 'price' THEN
      UPDATE products SET price=(m->>'price')::integer WHERE store_id=${storeId} AND image=m->>'image' AND name=m->>'expected_name' AND topping_id IS NULL;
    END IF;
  END LOOP;
  INSERT INTO menu_import_runs(store_id,source,snapshot_hash) VALUES(${storeId},run_source,'${hash}');
  INSERT INTO audit_events(staff_name,store_id,action,resource) VALUES('reviewed-menu-import',${storeId},'menu.prices',source_key||':${hash}');
END
$menu_prices$;
`;
}

if (process.argv[1] === fileURLToPath(import.meta.url)) {
  const pricesOnly = process.argv.includes('--prices-only');
  const ingredientsOnly = process.argv.includes('--ingredients-only');
  const sql = await prepareYandexImport(Number(process.env.STORE_ID), {
    pricesOnly,
    ingredientsOnly,
  });
  await mkdir(new URL('artifacts/', root), { recursive: true });
  const target = new URL(
    pricesOnly
      ? 'artifacts/import-yandex-prices.sql'
      : ingredientsOnly
        ? 'artifacts/import-yandex-ingredients.sql'
        : 'artifacts/import-yandex-menu.sql',
    root,
  );
  await writeFile(target, sql);
  console.log(
    'Verified 21 photos; prepared ' + fileURLToPath(target) + '. No database changes made.',
  );
}
