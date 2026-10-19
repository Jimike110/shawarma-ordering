import { test, expect } from './fixtures';

test('catalogue plus offers optional toppings on every addition and plain items add directly', async ({
  page,
  request,
}) => {
  const menu = await (await request.get('/api/menu')).json();
  const optional = {
    ...menu.products[0],
    id: 900001,
    name: 'Блюдо с добавками',
    price: 300,
    available: true,
    options: [{ id: 'extra-cheese', label: 'Добавить сыр', price: 50 }],
    option_groups: [],
  };
  const plain = { ...optional, id: 900002, name: 'Блюдо без добавок', options: [] };
  await page.route('**/api/stores/belorusskaya-4/menu', (route) =>
    route.fulfill({
      json: { ...menu, accepting_orders: true, products: [optional, plain] },
    }),
  );
  await page.goto('/s/belorusskaya-4');
  const details = page.getByRole('dialog', { name: optional.name, exact: true });
  const card = page.locator('.product-card').filter({ hasText: optional.name });
  const add = details.getByRole('button', { name: /^В корзину ·/ });

  await card.getByRole('button', { name: 'В корзину: ' + optional.name, exact: true }).click();
  await expect(details).toBeVisible();
  await expect(add).toBeEnabled();
  await expect(details.getByRole('checkbox', { name: /Добавить сыр/ })).not.toBeChecked();
  await expect(page.getByRole('button', { name: 'Открыть корзину' })).toHaveCount(0);
  await details.getByRole('button', { name: 'Закрыть товар' }).click();
  await expect(page.getByRole('button', { name: 'Открыть корзину' })).toHaveCount(0);

  // Optional choices can be skipped, but a repeat catalogue plus must offer them again.
  await card.getByRole('button', { name: 'В корзину: ' + optional.name, exact: true }).click();
  await add.click();
  await card.getByRole('button', { name: 'Добавить: ' + optional.name, exact: true }).click();
  await expect(details).toBeVisible();
  await details.getByRole('checkbox', { name: /Добавить сыр/ }).check();
  await expect(add).toContainText('350');
  await add.click();
  await expect(card.getByLabel('Количество', { exact: true })).toHaveText('1');

  // Decreasing the plain variant never opens details; its next addition still does.
  await card.getByRole('button', { name: 'Уменьшить: ' + optional.name, exact: true }).click();
  await expect(details).not.toBeVisible();
  await card.getByRole('button', { name: 'В корзину: ' + optional.name, exact: true }).click();
  await expect(details).toBeVisible();
  await expect(details.getByRole('checkbox', { name: /Добавить сыр/ })).not.toBeChecked();
  await details.getByRole('button', { name: 'Закрыть товар' }).click();

  await page.getByRole('button', { name: 'В корзину: ' + plain.name, exact: true }).click();
  await expect(details).not.toBeVisible();
  await page.getByRole('button', { name: 'Добавить: ' + plain.name, exact: true }).click();
  const plainCard = page.locator('.product-card').filter({ hasText: plain.name });
  await expect(plainCard.getByLabel('Количество', { exact: true })).toHaveText('2');
  await page.getByRole('button', { name: 'Открыть корзину' }).click();
  const basket = page.getByRole('dialog', { name: 'Ваш заказ', exact: true });
  const topped = basket.locator('.cart-line').filter({ hasText: optional.name });
  await expect(topped).toHaveCount(1);
  await expect(topped).toContainText('Добавить сыр');
  await expect(basket.locator('.cart-summary')).toContainText('950');
});

test('nutrition and required sauce choices survive product editing and mobile checkout', async ({
  page,
  request,
  browser,
}) => {
  const origin = process.env.E2E_BASE_URL ?? 'http://localhost:5173';
  const product = {
    name: 'Проверка меню: картофель',
    description: 'Synthetic menu details fixture',
    price: 220,
    image: '/images/menu/yandex-eats/3031538546.jpg',
    weight: '150 г',
    category: 'Тест',
    available: true,
    sort_order: 999,
    ingredients: '',
    allergens: '',
    nutrition: { basis: '100g', calories: 170, proteins: 2, fats: 11, carbohydrates: 16 },
    options: [
      { id: 'fixture-sauce', label: 'Соус тестовый', price: 0 },
      { id: 'fixture-bbq', label: 'Соус BBQ тестовый', price: 20 },
    ],
    option_groups: [
      {
        id: 'fixture-sauces',
        name: 'Выберите соус',
        min_selected: 1,
        max_selected: 1,
        option_ids: ['fixture-sauce', 'fixture-bbq'],
      },
    ],
  };
  const created = await request.post('/api/owner/menu/products', {
    headers: { Origin: origin },
    data: product,
  });
  expect(created.status()).toBe(200);
  const master = await created.json();
  const saved = (await (await request.get('/api/menu')).json()).products.find(
    (p: any) => p.name === product.name,
  );
  expect(saved).toBeTruthy();
  expect(
    (
      await request.patch('/api/staff/stores/1/products/' + saved.id + '/availability', {
        headers: { Origin: origin },
        data: { available: true },
      })
    ).ok(),
  ).toBe(true);
  const adminContext = await browser.newContext({
    baseURL: origin,
    storageState: 'artifacts/e2e-owner-state.json',
  });
  try {
    await page.goto('/s/belorusskaya-4');
    await page.getByRole('button', { name: 'В корзину: ' + product.name, exact: true }).click();
    const dialog = page.getByRole('dialog', { name: product.name, exact: true });
    await expect(dialog).toBeVisible();
    await expect(dialog.getByRole('region', { name: 'Пищевая ценность' })).toContainText(
      'На 100 г',
    );
    const add = dialog.getByRole('button', { name: /^В корзину ·/ });
    await expect(add).toBeDisabled();
    for (const width of [320, 390, 768, 1440]) {
      await page.setViewportSize({ width, height: 900 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.screenshot({ path: `artifacts/menu-import/product-${width}.png` });
    }
    await dialog.getByRole('radio', { name: /Соус тестовый/ }).check();
    await dialog.getByRole('radio', { name: /Соус BBQ тестовый/ }).check();
    await expect(dialog.getByRole('radio', { name: /Соус тестовый/ })).not.toBeChecked();
    await dialog.getByRole('button', { name: 'Добавить: Количество товара' }).click();
    await expect(add).toContainText('480');
    await add.click();
    await page.setViewportSize({ width: 390, height: 900 });
    await page.getByRole('button', { name: 'Открыть корзину' }).click();
    await expect(
      page
        .getByRole('dialog', { name: 'Ваш заказ', exact: true })
        .locator('.cart-line')
        .filter({ hasText: product.name }),
    ).toContainText('Соус BBQ тестовый');
    await page.getByRole('button', { name: 'Оформить заказ' }).click();
    await expect(page.getByRole('button', { name: /Заказать ·/ })).toContainText('480');
    const admin = await adminContext.newPage();
    await admin.goto('/owner/menu');
    await admin
      .locator('.owner-catalog-row')
      .filter({ hasText: product.name })
      .getByRole('button', { name: 'Изменить' })
      .click();
    await expect(admin.getByRole('checkbox', { name: 'Указать КБЖУ' })).toBeChecked();
    await expect(admin.getByLabel('Минимум вариантов', { exact: true })).toHaveValue('1');
    await admin.getByRole('button', { name: 'Сохранить', exact: true }).click();
    await expect(admin.locator('.product-editor')).toHaveCount(0);
    const after = (await (await request.get('/api/staff/stores/1/menu')).json()).products.find(
      (p: { id: number }) => p.id === saved.id,
    );
    expect(after.nutrition).toEqual(product.nutrition);
    expect(after.option_groups).toEqual(product.option_groups);
  } finally {
    await adminContext.close();
    const removed = await request.delete('/api/owner/menu/products/' + master.id, {
      headers: { Origin: origin },
    });
    expect(removed.status()).toBe(200);
  }
});
