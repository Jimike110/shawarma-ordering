import { describe, expect, it } from 'vitest';
import { type Product } from '@/shared/api/types';
import { selectionIssue } from './productOptions';

const product = {
  id: 1,
  name: 'Картофель фри',
  price: 220,
  available: true,
  options: [
    { id: 'a', label: 'Соус', price: 0 },
    { id: 'b', label: 'BBQ', price: 20 },
    { id: 'cheese', label: 'Сыр', price: 100 },
  ],
  option_groups: [
    { id: 'sauce', name: 'Соус', min_selected: 1, max_selected: 1, option_ids: ['a', 'b'] },
  ],
} as Product;

describe('product selection rules', () => {
  it('rejects missing/excess choices while allowing independent ungrouped extras', () => {
    expect(selectionIssue(product, [])).toContain('выберите 1');
    expect(selectionIssue(product, ['a', 'b'])).toContain('не более 1');
    expect(selectionIssue(product, ['b', 'cheese'])).toBe('');
    expect(
      selectionIssue(
        { ...product, options: product.options.map((o) => ({ ...o, available: false })) },
        ['a'],
      ),
    ).toContain('недоступны');
  });
  it('keeps legacy optional extras valid without requiring new choices', () => {
    expect(selectionIssue({ ...product, option_groups: [] }, [])).toBe('');
    expect(selectionIssue({ ...product, option_groups: [] }, ['cheese'])).toBe('');
  });
});
