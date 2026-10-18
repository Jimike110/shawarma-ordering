import { beforeEach, expect, test } from 'vitest';
import { forgetSupportLink, newSupportToken, saveSupportLink, supportLinks } from './supportAccess';

beforeEach(() => localStorage.clear());
test('private support access is random, bounded and separate from order history', () => {
  localStorage.setItem('shawarma-orders', 'preserved');
  const tokens = Array.from({ length: 12 }, newSupportToken);
  expect(new Set(tokens).size).toBe(12);
  tokens.forEach(saveSupportLink);
  saveSupportLink(tokens[11]);
  saveSupportLink('invalid');
  expect(supportLinks()).toEqual(tokens.slice(2).reverse());
  forgetSupportLink(tokens[11]);
  expect(supportLinks()).toHaveLength(9);
  expect(localStorage.getItem('shawarma-orders')).toBe('preserved');
});
test('malformed or unavailable browser storage does not fabricate access', () => {
  localStorage.setItem('shawarma-support-links', '[null,12,"invalid"]');
  expect(supportLinks()).toEqual([]);
  localStorage.setItem('shawarma-support-links', 'broken json');
  expect(supportLinks()).toEqual([]);
});
