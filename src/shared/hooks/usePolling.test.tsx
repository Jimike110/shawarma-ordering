import { act, renderHook } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { usePolling } from '@/shared/hooks/usePolling';
import { ApiError } from '@/shared/api/client';

afterEach(() => {
  vi.useRealTimers();
  vi.restoreAllMocks();
});

async function flush() {
  await act(async () => {
    await Promise.resolve();
    await Promise.resolve();
  });
}

describe('automatic refresh', () => {
  it('makes no requests hidden, aborts obsolete work and resumes once on return', async () => {
    vi.useFakeTimers();
    let visibility = 'visible';
    vi.spyOn(document, 'visibilityState', 'get').mockImplementation(
      () => visibility as DocumentVisibilityState,
    );
    const load = vi.fn().mockResolvedValue('fresh');
    renderHook(() => usePolling(load, 5000));
    await flush();
    visibility = 'hidden';
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(load).toHaveBeenCalledTimes(1);
    visibility = 'visible';
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
    });
    expect(load).toHaveBeenCalledTimes(2);
  });
  it('allows explicit background kitchen monitoring, but no offline requests', async () => {
    vi.useFakeTimers();
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden');
    const online = vi.spyOn(navigator, 'onLine', 'get').mockReturnValue(true);
    const load = vi.fn().mockResolvedValue('queue');
    renderHook(() => usePolling(load, 5000, true, undefined, { background: true }));
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(10000);
    });
    expect(load).toHaveBeenCalledTimes(3);
    online.mockReturnValue(false);
    await act(async () => {
      window.dispatchEvent(new Event('offline'));
      await vi.advanceTimersByTimeAsync(20000);
    });
    expect(load).toHaveBeenCalledTimes(3);
    online.mockReturnValue(true);
    await act(async () => {
      window.dispatchEvent(new Event('online'));
    });
    expect(load).toHaveBeenCalledTimes(4);
  });
  it('does not recheck terminal receipts on visibility or connectivity events', async () => {
    vi.useFakeTimers();
    const load = vi.fn().mockResolvedValue({ status: 'completed' });
    const complete = () => true;
    const q = renderHook(() => usePolling(load, 5000, true, complete));
    await flush();
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new Event('online'));
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(load).toHaveBeenCalledTimes(1);
    await act(async () => {
      q.result.current.refresh();
    });
    expect(load).toHaveBeenCalledTimes(2);
  });
  it('honors server cooldowns on reconnect and backs off repeated failures', async () => {
    vi.useFakeTimers();
    const load = vi
      .fn()
      .mockRejectedValueOnce(new ApiError('slow down', 429, undefined, 30000))
      .mockResolvedValue('ok');
    const hook = renderHook(() => usePolling(load, 5000));
    await flush();
    await act(async () => {
      window.dispatchEvent(new Event('online'));
      hook.result.current.refresh();
      await vi.advanceTimersByTimeAsync(29999);
    });
    expect(load).toHaveBeenCalledTimes(1);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(1);
    });
    expect(load).toHaveBeenCalledTimes(2);
  });
  it('one-shot reads have no recurring timer', async () => {
    vi.useFakeTimers();
    const load = vi.fn().mockResolvedValue('document');
    renderHook(() => usePolling(load, null));
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(3600000);
    });
    expect(load).toHaveBeenCalledTimes(1);
  });
  it('retries a failed native-triggered read without restoring successful idle polling', async () => {
    vi.useFakeTimers();
    const load = vi.fn().mockRejectedValueOnce(new Error('temporary')).mockResolvedValue('queue');
    renderHook(() => usePolling(load, null, true, undefined, { retryInterval: 5000 }));
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(load).toHaveBeenCalledTimes(2);
    await act(async () => {
      await vi.advanceTimersByTimeAsync(60000);
    });
    expect(load).toHaveBeenCalledTimes(2);
  });
  it('clears a previous order when the private link changes', async () => {
    const first = vi.fn().mockResolvedValue('first-order');
    const next = vi.fn(() => new Promise<string>(() => {}));
    const hook = renderHook(({ load }) => usePolling(load), { initialProps: { load: first } });
    await flush();
    expect(hook.result.current.data).toBe('first-order');
    hook.rerender({ load: next });
    await flush();
    expect(hook.result.current.data).toBeNull();
    expect(hook.result.current.loading).toBe(true);
  });
  it('loads immediately and receives a kitchen status change on the next tick', async () => {
    vi.useFakeTimers();
    const load = vi
      .fn()
      .mockResolvedValueOnce({ status: 'new' })
      .mockResolvedValue({ status: 'ready' });
    const hook = renderHook(() => usePolling(load, 5000));
    await flush();
    expect(hook.result.current.data).toEqual({ status: 'new' });
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(hook.result.current.data).toEqual({ status: 'ready' });
    expect(load).toHaveBeenCalledTimes(2);
  });
  it('keeps the last status during an error and recovers on the next tick', async () => {
    vi.useFakeTimers();
    const load = vi
      .fn()
      .mockResolvedValueOnce('new')
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValue('ready');
    const hook = renderHook(() => usePolling(load, 5000));
    await flush();
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(hook.result.current.data).toBe('new');
    expect(hook.result.current.error).toBe('offline');
    await act(async () => {
      await vi.advanceTimersByTimeAsync(5000);
    });
    expect(hook.result.current.data).toBe('ready');
    expect(hook.result.current.error).toBe('');
  });
  it('does not overlap requests and aborts on unmount', async () => {
    vi.useFakeTimers();
    const load = vi.fn((_signal: AbortSignal) => new Promise<string>(() => {}));
    const hook = renderHook(() => usePolling(load, 5000));
    await act(async () => {
      await vi.advanceTimersByTimeAsync(20000);
    });
    expect(load).toHaveBeenCalledTimes(1);
    const signal = load.mock.calls[0][0];
    hook.unmount();
    expect(signal.aborted).toBe(true);
  });
  it('refreshes when internet connectivity returns', async () => {
    const load = vi.fn().mockResolvedValue('ok');
    renderHook(() => usePolling(load));
    await flush();
    await act(async () => {
      window.dispatchEvent(new Event('online'));
    });
    expect(load).toHaveBeenCalledTimes(2);
  });
  it('does not poll a disabled private view', async () => {
    const load = vi.fn();
    renderHook(() => usePolling(load, 5000, false));
    await flush();
    expect(load).not.toHaveBeenCalled();
  });
});
