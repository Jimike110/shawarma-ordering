import { describe, expect, it } from 'vitest';
import { moneyInput } from './billingTypes';
describe('manual settlement amounts', () => {
  it('preserves kopecks and negative adjustments without floating-point rounding', () => {
    expect(moneyInput('0,29')).toBe(29);
    expect(moneyInput('1000.1')).toBe(100010);
    expect(moneyInput('-12,34')).toBe(-1234);
    expect(moneyInput('999999999.99')).toBe(99999999999);
  });
  it('rejects ambiguous and over-precision input instead of silently rounding', () => {
    for (const value of ['', '1e3', '1.001', '1,000.00', 'NaN', '1000000000'])
      expect(moneyInput(value)).toBeNull();
  });
});
