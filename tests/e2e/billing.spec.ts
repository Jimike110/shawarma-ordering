import { test, expect } from './fixtures';

test('owner sees billing separately and cannot edit provider rates', async ({
  browser,
  request,
}) => {
  const response = await request.get('/api/provider/summary');
  expect(response.status()).toBe(403);
  const context = await browser.newContext({
    storageState: 'artifacts/e2e-owner-state.json',
    baseURL: process.env.E2E_BASE_URL ?? 'http://localhost:5173',
  });
  const page = await context.newPage();
  try {
    await page.goto('/owner/billing?view=rates');
    await expect(page.getByRole('heading', { name: 'Ставки на единицу' })).toBeVisible();
    await expect(page.getByLabel(/^Ставка:/)).toHaveCount(0);
    await expect(
      page.getByRole('navigation', { name: 'Разделы владельца' }).first().getByRole('link'),
    ).toHaveCount(4);
    for (const width of [320, 390, 768, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.screenshot({ path: `artifacts/billing/owner-${width}.png`, fullPage: true });
    }
    await page.reload();
    await expect(page.getByRole('heading', { name: 'Ставки на единицу' })).toBeVisible();
  } finally {
    await context.close();
  }
});

test('provider rates retain the action through reauthentication and preserve customer prices', async ({
  page,
}) => {
  // UI fixture only; real provider authorization and accounting are covered by PostgreSQL tests.
  const now = new Date().toISOString();
  let rate = 10,
    attempts = 0,
    confirmed = false;
  const keys: string[] = [];
  await page.route('**/api/auth/me', (route) =>
    route.fulfill({
      json: {
        id: 999,
        username: 'provider',
        display_name: 'Поставщик',
        owner: false,
        active: true,
        password_required: false,
        memberships: [],
        account_type: 'provider',
      },
    }),
  );
  await page.route('**/api/auth/reauthenticate', async (route) => {
    confirmed = true;
    await route.fulfill({ json: { confirmed: true } });
  });
  await page.route('**/api/provider/**', async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (route.request().method() === 'POST') {
      const body = route.request().postDataJSON();
      keys.push(body.key);
      attempts++;
      if (!confirmed)
        return route.fulfill({
          status: 403,
          json: { code: 'reauthentication_required', error: 'Подтвердите пароль.' },
        });
      expect(body.rate).toBe(20);
      expect(body.version).toBe(1);
      expect(body.confirm).toBe(true);
      rate = body.rate;
      return route.fulfill({ json: { version: 2, rate } });
    }
    if (path.endsWith('/summary'))
      return route.fulfill({
        json: {
          enabled: true,
          week: '2026-10-12',
          stores: [{ id: 1, address: 'Тестовая точка', archived: false }],
          totals: {
            accrued: 2000,
            adjusted: 0,
            expected: 1000,
            outstanding: 2000,
            received: 0,
            reported: 0,
            completed_orders: 1,
            credit: 0,
          },
        },
      });
    if (path.endsWith('/rates'))
      return route.fulfill({
        json: {
          items: [
            {
              id: 1,
              kind: 'product',
              name: 'Тестовая шаверма',
              price: 390,
              rate,
              version: rate === 10 ? 1 : 2,
            },
          ],
          history: [{ id: 1, name: 'Тестовая шаверма', rate, created_at: now, actor_id: 999 }],
        },
      });
    if (path.endsWith('/orders'))
      return route.fulfill({
        json: {
          orders: [
            {
              id: 1,
              number: 102,
              store_id: 1,
              address: 'Тестовая точка',
              status: 'completed',
              created_at: now,
              completed_at: now,
              expected: 2000,
              items: [
                { name: 'Тестовая шаверма', quantity: 2, price: 390, rate: 10, rate_version: 1 },
              ],
            },
          ],
        },
      });
    return route.fulfill({
      json: {
        statements: [],
        payments: [],
        adjustments: [],
        entries: [],
        current_week: '2026-10-12',
      },
    });
  });
  await page.goto('/provider/rates');
  const input = page.getByLabel('Ставка: Тестовая шаверма');
  await expect(input).toHaveValue('10');
  for (const width of [320, 390, 768, 1440]) {
    await page.setViewportSize({ width, height: 900 });
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    await page.screenshot({ path: `artifacts/billing/provider-${width}.png`, fullPage: true });
  }
  await input.fill('20');
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Подтверждение действия' });
  await expect(dialog).toContainText('Цена для гостя остаётся 390 ₽');
  await dialog.getByRole('button', { name: 'Подтвердить', exact: true }).click();
  await dialog.getByLabel('Ваш пароль').fill('synthetic-ui-password');
  await dialog.getByRole('button', { name: 'Подтвердить пароль и продолжить' }).click();
  await expect(dialog).toBeHidden();
  await expect(input).toHaveValue('20');
  expect(attempts).toBe(2);
  expect(keys[0]).toBe(keys[1]);
  await page.getByRole('link', { name: 'Заказы', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: 'Заказы и зафиксированные ставки' }),
  ).toBeVisible();
  await expect(page.getByText('2 × 10 ₽ = 20 ₽', { exact: true })).toBeVisible();
  await page.reload();
  await expect(
    page.getByRole('heading', { name: 'Заказы и зафиксированные ставки' }),
  ).toBeVisible();
  await page.goBack();
  await expect(page.getByRole('heading', { name: 'Ставки на единицу' })).toBeVisible();
});
