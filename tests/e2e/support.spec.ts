import { test, expect } from './fixtures';
import { mkdir } from 'node:fs/promises';

const origin = new URL(process.env.E2E_BASE_URL ?? 'http://localhost:5173').origin;
test('FAQ widget, private conversation, owner reply and Telegram help entry', async ({
  page,
  request,
  browser,
}) => {
  // Explicitly approve synthetic support documents only in the disposable test database.
  // Most full-suite runs already have a recently confirmed owner. Confirm only
  // if the sensitive draft write requests it, preserving real throttling.
  const state = await (await request.get('/api/owner/privacy')).json();
  const draftRequest = {
    headers: { Origin: origin },
    data: {
      revision: state.revision,
      draft: { ...state.draft, support_messages: true, approved: true },
    },
  };
  let saved = await request.put('/api/owner/privacy/draft', draftRequest);
  if (saved.status() === 403 && (await saved.json()).code === 'reauthentication_required') {
    const confirmed = await request.post('/api/auth/reauthenticate', {
      headers: { Origin: origin },
      data: { password: process.env.E2E_KITCHEN_PASSWORD },
    });
    expect(confirmed.ok()).toBe(true);
    saved = await request.put('/api/owner/privacy/draft', draftRequest);
  }
  expect(saved.ok()).toBe(true);
  const published = await request.post('/api/owner/privacy/publish', {
    headers: { Origin: origin },
    data: { revision: (await saved.json()).revision },
  });
  expect(published.ok()).toBe(true);

  await page.goto('/s/belorusskaya-4');
  await page.getByRole('button', { name: 'Помощь', exact: true }).click();
  const dialog = page.getByRole('dialog', { name: 'Чем помочь?' });
  await expect(dialog).toBeVisible();
  await dialog.getByText('Как заказать и оплатить?', { exact: true }).click();
  await expect(dialog.getByText(/Оплата — на месте при получении/)).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(dialog).not.toBeVisible();
  await expect(page.getByRole('button', { name: 'Помощь', exact: true })).toBeFocused();
  await page.getByRole('button', { name: 'Помощь', exact: true }).click();
  await page.getByRole('link', { name: 'Написать владельцу', exact: true }).click();
  const consent = page.getByRole('checkbox');
  await expect(consent).not.toBeChecked();
  await page
    .getByLabel('Сообщение', { exact: true })
    .fill('Синтетический вопрос для проверки поддержки');
  await Promise.all([
    page.waitForEvent('dialog').then((d) => d.dismiss()),
    page.getByRole('link', { name: '← В меню', exact: true }).click(),
  ]);
  await expect(page.getByRole('textbox', { name: 'Сообщение', exact: true })).toHaveValue(
    'Синтетический вопрос для проверки поддержки',
  );
  await expect(
    page.getByRole('button', { name: 'Отправить обращение', exact: true }),
  ).toBeDisabled();
  await consent.check();
  // Simulate a lost response after the server has committed creation.
  let attempts = 0;
  await page.route('**/api/support/threads', async (route) => {
    attempts++;
    if (attempts === 1) {
      await route.fetch();
      await route.abort('failed');
    } else await route.continue();
  });
  await page.getByRole('button', { name: 'Отправить обращение', exact: true }).click();
  await expect(page.getByRole('button', { name: 'Повторить отправку', exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Повторить отправку', exact: true }).click();
  await expect(page).toHaveURL(/\/help#[A-Za-z0-9_-]{43}$/);
  const privateURL = page.url();
  await expect(
    page.getByText('Синтетический вопрос для проверки поддержки', { exact: true }),
  ).toBeVisible();
  const threadHeading = await page.locator('.support-thread .muted').innerText();
  const id = threadHeading.match(/№(\d+)/)![1];
  const list = await (await request.get('/api/owner/support')).json();
  expect(list.filter((t: { id: number }) => String(t.id) === id)).toHaveLength(1);
  const stored = await page.evaluate(() => JSON.stringify(localStorage));
  expect(stored).not.toContain('Синтетический вопрос');

  const adminContext = await browser.newContext({ storageState: 'artifacts/e2e-owner-state.json' });
  const admin = await adminContext.newPage();
  await admin.goto('/owner/support?thread=' + id);
  await expect(
    admin.getByText('Синтетический вопрос для проверки поддержки', { exact: true }),
  ).toBeVisible();
  await admin
    .getByLabel('Ответ гостю', { exact: true })
    .fill('Ответ владельца: спасибо за вопрос.');
  await admin.getByRole('button', { name: 'Отправить', exact: true }).click();
  await expect(
    admin.getByText('Ответ владельца: спасибо за вопрос.', { exact: true }),
  ).toBeVisible();
  const statusFilter = admin.getByRole('combobox', { name: 'Статус', exact: true });
  if (!(await statusFilter.isVisible())) {
    await admin.getByRole('button', { name: '← Все обращения', exact: true }).click();
  }
  await statusFilter.selectOption('all');
  await admin.getByRole('button', { name: new RegExp('№' + id + ' ·') }).click();
  await expect(
    admin.getByText('Ответ владельца: спасибо за вопрос.', { exact: true }),
  ).toBeVisible();
  await page.reload();
  await expect(
    page.getByText('Ответ владельца: спасибо за вопрос.', { exact: true }),
  ).toBeVisible();

  await mkdir('artifacts/support', { recursive: true });
  for (const width of [320, 390, 768, 1440]) {
    for (const [p, label] of [
      [page, 'guest'],
      [admin, 'owner'],
    ] as const) {
      await p.setViewportSize({ width, height: 900 });
      await p.evaluate(() => window.scrollTo(0, 0));
      expect(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
      await p.screenshot({ path: `artifacts/support/${label}-${width}.png`, fullPage: true });
    }
  }
  await page.goto('/tg/help#' + privateURL.split('#')[1]);
  await expect(
    page.getByText('Ответ владельца: спасибо за вопрос.', { exact: true }),
  ).toBeVisible();
  await page.getByText('Ваши данные и личная ссылка', { exact: true }).click();
  page.once('dialog', (d) => d.accept());
  await page.getByRole('button', { name: 'Удалить переписку', exact: true }).click();
  await expect(page).toHaveURL(/\/tg\/help$/);
  await page.goto(privateURL);
  await expect(page.getByText(/Обращение недоступно/)).toBeVisible();
  await adminContext.close();
});

test.afterEach(async ({ page }) => {
  await page.unrouteAll({ behavior: 'wait' });
});

test('Telegram help respects top/bottom insets and remains usable above the basket', async ({
  page,
}) => {
  await page.route('https://telegram.org/js/telegram-web-app.js', (r) =>
    r.fulfill({ contentType: 'application/javascript', body: 'window.Telegram={};' }),
  );
  await page.route('**/api/telegram/config', (r) =>
    r.fulfill({ json: { ready: true, bot_username: 'SyntheticTestBot' } }),
  );
  await page.setViewportSize({ width: 320, height: 844 });
  await page.goto('/tg/s/belorusskaya-4');
  await page.getByRole('button', { name: 'В корзину: Классическая' }).click();
  await page.evaluate(() => {
    document.documentElement.style.setProperty('--tg-top', '48px');
    document.documentElement.style.setProperty('--tg-bottom', '72px');
  });
  const launcher = page.getByRole('button', { name: 'Помощь', exact: true });
  const box = await launcher.boundingBox();
  expect(box!.y + box!.height).toBeLessThanOrEqual(844 - 72);
  await launcher.click();
  const dialog = page.getByRole('dialog', { name: 'Чем помочь?' });
  const bounds = await dialog.boundingBox();
  expect(bounds!.y).toBeGreaterThanOrEqual(48);
  expect(bounds!.y + bounds!.height).toBeLessThanOrEqual(844 - 72);
  await expect(dialog.getByRole('button', { name: 'Закрыть помощь' })).toBeInViewport();
  await dialog
    .getByRole('link', { name: 'Написать владельцу', exact: true })
    .scrollIntoViewIfNeeded();
  await expect(
    dialog.getByRole('link', { name: 'Написать владельцу', exact: true }),
  ).toBeInViewport();
  await page.keyboard.press('Escape');
  await expect(launcher).toBeFocused();
});
