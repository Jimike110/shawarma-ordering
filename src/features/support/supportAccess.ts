const storageKey = 'shawarma-support-links';
export const validSupportToken = (token: string) => /^[A-Za-z0-9_-]{43}$/.test(token);
export function supportLinks(): string[] {
  try {
    const value: unknown = JSON.parse(localStorage.getItem(storageKey) ?? '[]');
    return Array.isArray(value)
      ? value.filter((v): v is string => typeof v === 'string' && validSupportToken(v)).slice(0, 10)
      : [];
  } catch {
    return [];
  }
}
export function saveSupportLink(token: string) {
  if (!validSupportToken(token)) return;
  try {
    localStorage.setItem(
      storageKey,
      JSON.stringify([token, ...supportLinks().filter((t) => t !== token)].slice(0, 10)),
    );
  } catch {
    /* The private URL still works without browser storage. */
  }
}
export function forgetSupportLink(token: string) {
  try {
    localStorage.setItem(storageKey, JSON.stringify(supportLinks().filter((t) => t !== token)));
  } catch {}
}
export function newSupportToken() {
  const bytes = crypto.getRandomValues(new Uint8Array(32));
  return btoa(String.fromCharCode(...bytes))
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '');
}
