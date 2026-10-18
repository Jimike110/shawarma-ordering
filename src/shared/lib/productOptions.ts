import { type Product } from '@/shared/api/types';

export function selectionIssue(product: Product, selected: string[] = []) {
  if (selected.some((id) => !product.options?.some((o) => o.id === id && o.available !== false)))
    return 'Опции изменились или недоступны. Выберите их заново.';
  for (const group of product.option_groups ?? []) {
    const count = group.option_ids.filter((id) => selected.includes(id)).length;
    if (count < group.min_selected)
      return `«${group.name}»: выберите ${group.min_selected === group.max_selected ? group.min_selected : 'не менее ' + group.min_selected}.`;
    if (count > group.max_selected)
      return `«${group.name}»: можно выбрать не более ${group.max_selected}.`;
  }
  return '';
}
