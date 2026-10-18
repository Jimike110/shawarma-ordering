export type BillingSection = 'summary' | 'rates' | 'orders' | 'settlements';
export type BillingItem = {
  id: number;
  kind: string;
  name: string;
  price: number;
  rate: number;
  version: number;
};
export type BillingSummary = {
  enabled: boolean;
  week: string;
  stores: { id: number; address: string; archived: boolean }[];
  totals: {
    accrued: number;
    adjusted: number;
    expected: number;
    outstanding: number;
    received: number;
    reported: number;
    completed_orders: number;
    credit: number;
  };
};
export type BillingOrder = {
  id: number;
  number: number;
  store_id: number;
  address: string;
  status: string;
  created_at: string;
  completed_at: string | null;
  expected: number;
  items: { name: string; quantity: number; price: number; rate: number; rate_version: number }[];
};
export type RateHistory = {
  id: number;
  name: string;
  rate: number;
  created_at: string;
  actor_id: number;
};
export type BillingEntry = {
  id: number;
  kind: string;
  amount: number;
  store_id: number | null;
  number: number | null;
  billing_order_id: number | null;
  statement_id: number | null;
  posted_at: string;
  reason: string;
};
export type Statement = { id: number; week: string; total: number; allocated: number };
export type Payment = {
  id: number;
  amount: number;
  paid_on: string;
  reference: string;
  state: string;
  allocated: number;
};
export type Adjustment = {
  id: number;
  amount: number;
  reason: string;
  state: string;
  billing_order_id: number | null;
  store_id: number;
  quantity: number | null;
};
export type Settlements = {
  statements: Statement[];
  payments: Payment[];
  adjustments: Adjustment[];
  entries: BillingEntry[];
  current_week: string;
};
export type Activation = {
  hash: string;
  enabled: boolean;
  acknowledged: boolean;
  items: BillingItem[];
};
export type BillingData = Partial<{
  items: BillingItem[];
  history: RateHistory[];
  orders: BillingOrder[];
}> &
  Partial<Settlements>;
export type RunBilling = (
  section: string,
  payload: Record<string, unknown>,
  description: string,
  done?: () => void,
) => void;
export const billingMoney = (kopecks: number) =>
  (kopecks / 100).toLocaleString('ru-RU', { minimumFractionDigits: 0, maximumFractionDigits: 2 }) +
  ' ₽';
export const billingDate = (s: string) =>
  new Date(s.length === 10 ? s + 'T12:00:00+03:00' : s).toLocaleString('ru-RU', {
    timeZone: 'Europe/Moscow',
    ...(s.length === 10
      ? { year: 'numeric', month: 'short', day: 'numeric' }
      : { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' }),
  });
export function billingToday() {
  return new Intl.DateTimeFormat('sv-SE', { timeZone: 'Europe/Moscow' }).format(new Date());
}
export function moneyInput(s: string): number | null {
  if (!/^-?\d{1,9}([.,]\d{1,2})?$/.test(s)) return null;
  const negative = s.startsWith('-');
  const [whole, fraction = ''] = s.replace('-', '').replace(',', '.').split('.');
  return (Number(whole) * 100 + Number(fraction.padEnd(2, '0'))) * (negative ? -1 : 1);
}
