import { api, ApiError, json } from '@/shared/api/client';

interface TelegramWebApp {
  initData: string;
  colorScheme?: string;
  safeAreaInset?: { top: number; bottom: number };
  contentSafeAreaInset?: { top: number; bottom: number };
  ready(): void;
  expand(): void;
  isVersionAtLeast(version: string): boolean;
  setHeaderColor?(color: string): void;
  setBackgroundColor?(color: string): void;
  enableClosingConfirmation?(): void;
  disableClosingConfirmation?(): void;
  requestWriteAccess?(callback: (granted: boolean) => void): void;
  onEvent(name: string, callback: () => void): void;
  offEvent(name: string, callback: () => void): void;
  BackButton: {
    show(): void;
    hide(): void;
    onClick(cb: () => void): void;
    offClick(cb: () => void): void;
  };
}

declare global {
  interface Window {
    Telegram?: { WebApp?: TelegramWebApp };
  }
}

export const inTelegramEntry = () => /^\/tg(?:\/|$)/.test(window.location.pathname);

export const telegramApp = () => (inTelegramEntry() ? window.Telegram?.WebApp : undefined);

let session: { token: string; expires_at: string } | null = null;

let opening: Promise<string> | null = null;

let launchData = '';

let generation = 0;

let sessionRequest: AbortController | null = null;
let rejectedLaunch = '';

export function resetTelegramSession() {
  generation++;
  sessionRequest?.abort();
  sessionRequest = null;
  launchData = '';
  session = null;
  opening = null;
  rejectedLaunch = '';
}

export async function telegramToken(): Promise<string> {
  const app = telegramApp();
  if (!app?.initData) throw new Error('Откройте приложение через кнопку «Заказать» в Telegram.');
  if (launchData !== app.initData) {
    resetTelegramSession();
    launchData = app.initData;
  }
  if (rejectedLaunch === app.initData)
    throw new Error('Вход Telegram истёк. Закройте приложение и откройте его заново через бота.');
  if (session && Date.parse(session.expires_at) > Date.now() + 5000) return session.token;
  if (!opening) {
    const currentGeneration = generation;
    sessionRequest = new AbortController();
    opening = api<{ token: string; expires_at: string }>('/telegram/session', {
      method: 'POST',
      body: json({ init_data: app.initData }),
      credentials: 'omit',
      signal: sessionRequest.signal,
    })
      .then((value) => {
        if (generation !== currentGeneration)
          throw new Error('Вход Telegram изменился. Откройте заказ заново.');
        session = value;
        return value.token;
      })
      .catch((error) => {
        if (generation === currentGeneration && error instanceof ApiError && error.status === 401)
          rejectedLaunch = app.initData;
        throw error;
      })
      .finally(() => {
        if (generation === currentGeneration) {
          opening = null;
          sessionRequest = null;
        }
      });
  }
  return opening;
}

export async function telegramHeaders() {
  return { Authorization: 'Bearer ' + (await telegramToken()) };
}

// Do not use this wrapper for frozen checkout submission: accepted retries must
// reach the server even when a fresh Telegram session cannot be established.
export async function telegramApi<T>(path: string, options: RequestInit = {}): Promise<T> {
  const launch = telegramApp()?.initData;
  const token = await telegramToken();
  const request = async (value: string) => {
    const headers = new Headers(options.headers);
    // Headers normalizes names; replacing avoids combining old/new credentials.
    headers.set('Authorization', 'Bearer ' + value);
    const result = await api<T>(path, {
      ...options,
      credentials: 'omit',
      headers,
    });
    if (telegramApp()?.initData !== launch)
      throw new Error('Вход Telegram изменился. Откройте заказ заново.');
    return result;
  };
  try {
    return await request(token);
  } catch (error) {
    if (
      !(error instanceof ApiError) ||
      error.status !== 401 ||
      options.signal?.aborted ||
      telegramApp()?.initData !== launch
    )
      throw error;
    if (session?.token === token) resetTelegramSession();
    return request(await telegramToken());
  }
}

export function invalidateTelegramSession() {
  resetTelegramSession();
}

export function requestTelegramMessages(signal?: AbortSignal): Promise<boolean> {
  const app = telegramApp();
  if (!app?.initData || !app.isVersionAtLeast('6.9') || !app.requestWriteAccess)
    return Promise.resolve(false);
  return new Promise((resolve, reject) => {
    let settled = false;
    const finish = (granted?: boolean, error?: Error) => {
      if (settled) return;
      settled = true;
      clearTimeout(timer);
      signal?.removeEventListener('abort', abort);
      if (error) reject(error);
      else resolve(granted === true);
    };
    const abort = () => finish(false, new DOMException('Permission cancelled', 'AbortError'));
    const timer = setTimeout(
      () => finish(false, new Error('Telegram не ответил. Можно продолжить без уведомлений.')),
      15000,
    );
    signal?.addEventListener('abort', abort, { once: true });
    if (signal?.aborted) {
      abort();
      return;
    }
    try {
      app.requestWriteAccess!((granted) => finish(granted));
    } catch {
      finish(false, new Error('Не удалось запросить разрешение Telegram.'));
    }
  });
}

export function telegramClosingConfirmation(dirty: boolean) {
  const app = telegramApp();
  if (!app?.isVersionAtLeast('6.2')) return;
  if (dirty) app.enableClosingConfirmation?.();
  else app.disableClosingConfirmation?.();
}

export interface TelegramConfig {
  ready: boolean;
  bot_username: string;
}
