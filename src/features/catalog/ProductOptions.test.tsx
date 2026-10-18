import { useState } from 'react';
import { describe, expect, it } from 'vitest';
import { fireEvent, render, screen } from '@testing-library/react';
import { type Product } from '@/shared/api/types';
import { ProductOptions } from './ProductOptions';
import { NutritionInfo } from './NutritionInfo';

const product = {
  id: 1,
  options: [
    { id: 'a', label: 'Соус шаверма', price: 0 },
    { id: 'b', label: 'Соус BBQ', price: 0 },
  ],
  option_groups: [
    { id: 'sauce', name: 'Соус', min_selected: 1, max_selected: 1, option_ids: ['a', 'b'] },
  ],
} as Product;

function Choices() {
  const [selected, setSelected] = useState<string[]>([]);
  return (
    <>
      <ProductOptions product={product} selected={selected} onChange={setSelected} />
      <output>{selected.join(',')}</output>
    </>
  );
}

describe('product details', () => {
  it('starts without a selected sauce and replaces a single required choice', () => {
    render(<Choices />);
    const first = screen.getByRole('radio', { name: /Соус шаверма/ });
    expect(first).not.toBeChecked();
    fireEvent.click(first);
    fireEvent.click(screen.getByRole('radio', { name: /Соус BBQ/ }));
    expect(first).not.toBeChecked();
    expect(screen.getByRole('status')).toHaveTextContent('b');
  });
  it('shows the nutrition basis, preserves zero values and labels unknowns', () => {
    const { rerender } = render(
      <NutritionInfo
        value={{ basis: '100g', calories: 180, proteins: 0, fats: null, carbohydrates: 17 }}
      />,
    );
    expect(screen.getByText('На 100 г')).toBeVisible();
    expect(screen.getByText('0 г')).toBeVisible();
    expect(screen.getByText('—')).toBeVisible();
    rerender(<NutritionInfo value={null} />);
    expect(screen.queryByRole('region')).toBeNull();
  });
});
