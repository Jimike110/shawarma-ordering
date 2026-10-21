import { test, expect } from './fixtures';

async function advance(page: import('@playwright/test').Page, seconds: number) {
  // Give actual fetch responses time to settle between virtual timer ticks.
  for (let i = 0; i < seconds; i++) {
    await page.clock.runFor(1000);
    await new Promise((resolve) => setTimeout(resolve, 15));
  }
}

test('customer menus use lightweight state and stop all reads while hidden', async ({ page }) => {
  await page.clock.install();
  const requests: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/')) requests.push(new URL(r.url()).pathname);
  });
  await page.goto('/s/belorusskaya-4');
  await expect(page.locator('.product-card').first()).toBeVisible();
  requests.length = 0;
  await advance(page, 61);
  expect(requests).toEqual([
    '/api/stores/belorusskaya-4/menu/state',
    '/api/stores/belorusskaya-4/menu/state',
  ]);
  requests.length = 0;
  await page.evaluate(() => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'hidden' });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await advance(page, 61);
  expect(requests).toEqual([]);
  await page.evaluate(() => {
    Object.defineProperty(document, 'visibilityState', { configurable: true, value: 'visible' });
    document.dispatchEvent(new Event('visibilitychange'));
  });
  await expect.poll(() => requests.length).toBe(1);
  expect(requests[0]).toBe('/api/stores/belorusskaya-4/menu/state');
});

test('closed receipts and immutable documents have no recurring reads', async ({ page }) => {
  await page.clock.install();
  await page.route('**/api/orders/' + 'z'.repeat(43), (route) =>
    route.fulfill({
      json: {
        number: 999,
        status: 'completed',
        items: [],
        total: 330,
        created_at: new Date().toISOString(),
        estimated_ready_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      },
    }),
  );
  await page.goto('/track#' + 'z'.repeat(43));
  await expect(page.getByRole('heading', { name: 'ЗАКАЗ №999' })).toBeVisible();
  const requests: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/')) requests.push(r.url());
  });
  await advance(page, 61);
  expect(requests).toEqual([]);
  await page.goto('/privacy?version=1');
  await expect(page.locator('.privacy-document')).toBeVisible();
  requests.length = 0;
  await advance(page, 61);
  expect(requests).toEqual([]);
});

test('negotiated Android synchronization fetches only on revisions and falls back on failure', async ({
  page,
  request,
}) => {
  await page.context().addCookies((await request.storageState()).cookies);
  const menu = await (await request.get('/api/staff/stores/1/menu')).json();
  await page.addInitScript(
    ({ revision }) => {
      const state = {
        monitoring: true,
        authenticated: true,
        audio_ready: true,
        volume: 80,
        connection_ok: true,
        error: '',
        sync_protocol: 1,
        store_id: 1,
        orders_revision: '1',
        menu_revision: revision,
      };
      Object.assign(window, { reviewNativeState: state });
      window.YashaKitchen = {
        postMessage(message) {
          if (JSON.parse(message).action === 'state')
            queueMicrotask(() =>
              window.YashaKitchen?.onmessage?.({
                data: JSON.stringify(state),
              } as MessageEvent<string>),
            );
        },
      };
    },
    { revision: menu.menu_revision },
  );
  await page.clock.install();
  await page.goto('/staff/stores/1');
  await expect(page.locator('.kitchen')).toBeVisible();
  await advance(page, 3);
  const requests: string[] = [];
  page.on('request', (r) => {
    if (r.url().includes('/api/')) requests.push(new URL(r.url()).pathname);
  });
  await advance(page, 61);
  expect(requests).toEqual([]);
  await page.evaluate(() => {
    const state = (window as any).reviewNativeState;
    state.orders_revision = '2';
  });
  await advance(page, 3);
  expect(requests).toEqual(['/api/staff/stores/1/orders']);
  requests.length = 0;
  await page.evaluate(() => {
    (window as any).reviewNativeState.connection_ok = false;
  });
  await advance(page, 14);
  expect(requests.filter((p) => p.endsWith('/orders')).length).toBeGreaterThanOrEqual(2);
  requests.length = 0;
  await page.evaluate(() => {
    const s = (window as any).reviewNativeState;
    s.connection_ok = true;
    s.orders_revision = '3';
  });
  await advance(page, 4);
  requests.length = 0;
  await advance(page, 31);
  expect(requests).toEqual([]);
});
