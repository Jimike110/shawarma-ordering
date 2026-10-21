import { useCallback, useEffect, useRef, useState } from 'react';
import { ApiError, errorMessage } from '@/shared/api/client';

// Each request finishes before the next timer starts. Abort and generation checks
// prevent updates from a stale route or an unmounted component.
export function usePolling<T>(
  load: (signal: AbortSignal) => Promise<T>,
  interval: number | null = 5000,
  enabled = true,
  isComplete?: (data: T) => boolean,
  { background = false, retryInterval }: { background?: boolean; retryInterval?: number } = {},
) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState('');
  const [lastUpdated, setLastUpdated] = useState<Date | null>(null);
  const [loading, setLoading] = useState(true);
  const [version, setVersion] = useState(0);
  const generation = useRef(0);
  const previousLoad = useRef(load);
  const cooldown = useRef<{ load: typeof load; until: number } | null>(null);
  const refresh = useCallback(() => setVersion((value) => value + 1), []);
  useEffect(() => {
    if (previousLoad.current !== load) {
      previousLoad.current = load;
      setData(null);
      setError('');
      setLastUpdated(null);
      setLoading(true);
    }
    if (!enabled) {
      setLoading(false);
      return;
    }
    const id = ++generation.current;
    let timer: ReturnType<typeof setTimeout>;
    let running = false;
    let stopped = false;
    let complete = false;
    let failures = 0;
    let retryAt = cooldown.current?.load === load ? cooldown.current.until : 0;
    let resume = false;
    let controller: AbortController | null = null;
    const available = () =>
      navigator.onLine !== false && (background || document.visibilityState !== 'hidden');
    async function tick() {
      if (stopped || complete || !available()) return;
      if (running) {
        if (controller?.signal.aborted) resume = true;
        return;
      }
      clearTimeout(timer);
      if (Date.now() < retryAt) {
        timer = setTimeout(tick, retryAt - Date.now());
        return;
      }
      running = true;
      controller = new AbortController();
      const signal = controller.signal;
      let delay = interval;
      try {
        const next = await load(signal);
        if (!signal.aborted && !stopped && id === generation.current) {
          complete = isComplete?.(next) ?? false;
          failures = 0;
          retryAt = 0;
          cooldown.current = null;
          setData(next);
          setError('');
          setLastUpdated(new Date());
        }
      } catch (e) {
        if (!signal.aborted && !stopped && id === generation.current) {
          setError(errorMessage(e));
          failures++;
          complete = e instanceof ApiError && [401, 403, 404, 410].includes(e.status);
          if (e instanceof ApiError && e.retryAfterMs) {
            retryAt = Date.now() + e.retryAfterMs;
            cooldown.current = { load, until: retryAt };
          }
          const retryBase = interval ?? retryInterval;
          if (retryBase !== null && retryBase !== undefined)
            delay = Math.max(
              Math.min(retryBase * 2 ** Math.min(failures - 1, 5), 120000),
              e instanceof ApiError ? (e.retryAfterMs ?? 0) : 0,
            );
        }
      } finally {
        running = false;
        if (!stopped) {
          setLoading(false);
          if (resume && available() && !complete) {
            resume = false;
            void tick();
          } else if (!complete && available() && delay !== null) timer = setTimeout(tick, delay);
        }
      }
    }
    const visible = () => {
      if (available()) void tick();
      else {
        resume = false;
        clearTimeout(timer);
        controller?.abort();
      }
    };
    const online = () => {
      void tick();
    };
    void tick();
    document.addEventListener('visibilitychange', visible);
    window.addEventListener('online', online);
    window.addEventListener('offline', visible);
    return () => {
      stopped = true;
      clearTimeout(timer);
      controller?.abort();
      document.removeEventListener('visibilitychange', visible);
      window.removeEventListener('online', online);
      window.removeEventListener('offline', visible);
    };
  }, [load, interval, enabled, version, isComplete, background, retryInterval]);
  // A scope change must hide the old result in the same render, before effects run.
  const current = previousLoad.current === load;
  return {
    data: current ? data : null,
    error: current ? error : '',
    loading: current ? loading : true,
    lastUpdated: current ? lastUpdated : null,
    refresh,
  };
}
