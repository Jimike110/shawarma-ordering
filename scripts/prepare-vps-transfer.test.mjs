import { test } from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { prepareTransfer, transferSql } from './prepare-vps-transfer.mjs';

const reference = JSON.parse(
  readFileSync(new URL('../config/menu-pickup.json', import.meta.url), 'utf8'),
);
function fixture() {
  return ['belorusskaya-4', 'medikov-3'].map((slug, store) => ({
    store: { slug, published: true, archived: false },
    settings: {
      paused: false,
      prep_minutes: 10,
      pause_message: '',
      shop_name: 'Я@Ша',
      address: "Точка ' 4",
      city: 'Санкт-Петербург',
      phone: '',
      hours_note: '',
      map_url: '',
      opening_hours: [],
      schedule_enabled: false,
      demo_mode: false,
      latitude: null,
      longitude: null,
      landmark: '',
      entrance: '',
      password: 'must-not-export',
    },
    products: reference.products.map((p, i) => ({
      id: i + 1 + store * 23,
      name: p.name,
      description: p.description ?? '',
      price: p.price,
      image: p.image,
      weight: p.weight ?? '',
      category: p.category,
      available: store === 0,
      sort_order: p.sort_order,
      ingredients: p.ingredients ?? '',
      allergens: p.allergens ?? '',
      options: structuredClone(p.options ?? []),
      nutrition: p.nutrition ?? null,
      option_groups: p.option_groups ?? [],
      token: 'must-not-export',
    })),
  }));
}

test('central content shares no source IDs/secrets and retains separate store stock', () => {
  const result = prepareTransfer('https://example.test', fixture(), reference);
  assert.equal(result.snapshot.products.length, 23);
  assert.equal(result.snapshot.stores[0].stock[0].available, true);
  assert.equal(result.snapshot.stores[1].stock[0].available, false);
  assert.doesNotMatch(JSON.stringify(result), /must-not-export/);
  assert.equal(
    JSON.parse(result.manifestText).products[0].source_id,
    reference.products[0].source_id,
  );
});

test('divergent prices and ambiguous identities require review', () => {
  const menus = fixture();
  menus[1].products[0].price++;
  assert.throws(() => prepareTransfer('https://example.test', menus, reference), /differs/);
  menus[1].products[0] = structuredClone(menus[1].products[1]);
  assert.throws(
    () => prepareTransfer('https://example.test', menus, reference),
    /ambiguous or missing/,
  );
});

test('canonical toppings cannot be silently flattened into legacy options', () => {
  const menus = fixture();
  menus[0].products[0].options[0].topping_id = 3;
  assert.throws(
    () => prepareTransfer('https://example.test', menus, reference),
    /authenticated catalogue export/,
  );
});

test('source restrictions, original store and required fields are enforced', () => {
  for (const origin of [
    'http://example.test',
    'https://user:secret@example.test',
    'https://example.test/path',
  ])
    assert.throws(() => prepareTransfer(origin, fixture(), reference), /HTTPS/);
  assert.throws(
    () => prepareTransfer('https://example.test', fixture().slice(1), reference),
    /original/,
  );
  const menus = fixture();
  delete menus[0].settings.phone;
  assert.throws(
    () => prepareTransfer('https://example.test', menus, reference),
    /Missing public field/,
  );
});

test('generated SQL separates rollback previews, fresh guards and idempotent applies', () => {
  const sql = transferSql(prepareTransfer('https://example.test', fixture(), reference));
  assert.match(sql.settingsPreview, /ROLLBACK;/);
  assert.doesNotMatch(sql.settingsPreview, /COMMIT;/);
  assert.match(sql.settingsApply, /COMMIT;/);
  assert.match(sql.settingsApply, /published=false/);
  assert.match(sql.stockApply, /Menu content changed after import/);
  assert.match(sql.stockApply, /containing orders/);
  assert.match(sql.stockApply, /Identical transfer already applied/);
  assert.doesNotMatch(sql.settingsApply, /Точка '/);
});
