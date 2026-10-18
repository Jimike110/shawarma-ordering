import { type Product } from '@/shared/api/types';
import { rub } from '@/shared/lib/format';
import './productOptions.css';

export function ProductOptions({
  product,
  selected,
  onChange,
}: {
  product: Product;
  selected: string[];
  onChange: (ids: string[]) => void;
}) {
  const groups = product.option_groups ?? [];
  const grouped = new Set(groups.flatMap((group) => group.option_ids));
  const ungrouped = (product.options ?? []).filter((option) => !grouped.has(option.id));
  const sections = [
    ...groups,
    ...(ungrouped.length
      ? [
          {
            id: 'ungrouped',
            name: 'Добавить или изменить',
            min_selected: 0,
            max_selected: ungrouped.length,
            option_ids: ungrouped.map((o) => o.id),
          },
        ]
      : []),
  ];
  return (
    <>
      {sections.map((group) => {
        const single = group.max_selected === 1;
        const count = group.option_ids.filter((id) => selected.includes(id)).length;
        return (
          <fieldset className="product-options" key={group.id}>
            <legend>{group.name}</legend>
            <p className="field-hint">
              {group.min_selected > 0
                ? `Обязательно · выберите ${group.min_selected === group.max_selected ? group.min_selected : 'от ' + group.min_selected + ' до ' + group.max_selected}`
                : `Необязательно · до ${group.max_selected}`}
            </p>
            {group.option_ids.map((id) => {
              const option = product.options.find((o) => o.id === id);
              if (!option) return null;
              const checked = selected.includes(id);
              return (
                <label key={id} className={checked ? 'option-selected' : ''}>
                  <input
                    type={single && group.min_selected > 0 ? 'radio' : 'checkbox'}
                    name={'product-option-' + product.id + '-' + group.id}
                    disabled={
                      !checked &&
                      (option.available === false || (!single && count >= group.max_selected))
                    }
                    checked={checked}
                    onChange={(event) =>
                      onChange(
                        event.target.checked
                          ? [
                              ...(single
                                ? selected.filter((other) => !group.option_ids.includes(other))
                                : selected),
                              id,
                            ]
                          : selected.filter((other) => other !== id),
                      )
                    }
                  />
                  <span>
                    {option.label}
                    {option.portion ? ` · ${option.portion}` : ''}
                    {option.available === false ? ' · Недоступно' : ''}
                  </span>
                  <b>{option.price ? '+' + rub(option.price) : '0 ₽'}</b>
                </label>
              );
            })}
          </fieldset>
        );
      })}
    </>
  );
}
