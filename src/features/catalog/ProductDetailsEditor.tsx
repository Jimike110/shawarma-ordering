import { type Nutrition, type Product } from '@/shared/api/types';
import { nutritionBasis, nutritionLabels } from './NutritionInfo';

export function ProductDetailsEditor({
  value,
  onChange,
}: {
  value: Product;
  onChange: (patch: Partial<Product>) => void;
}) {
  return (
    <>
      <fieldset>
        <legend>Пищевая ценность</legend>
        <label className="checkbox-label">
          <input
            type="checkbox"
            checked={!!value.nutrition}
            onChange={(e) =>
              onChange({
                nutrition: e.target.checked
                  ? {
                      basis: '100g',
                      calories: null,
                      proteins: null,
                      fats: null,
                      carbohydrates: null,
                    }
                  : null,
              })
            }
          />
          Указать КБЖУ
        </label>
        {value.nutrition && (
          <>
            <label>
              Основание
              <select
                value={value.nutrition.basis}
                onChange={(e) =>
                  onChange({
                    nutrition: { ...value.nutrition!, basis: e.target.value as Nutrition['basis'] },
                  })
                }
              >
                {Object.entries(nutritionBasis).map(([key, label]) => (
                  <option key={key} value={key}>
                    {label}
                  </option>
                ))}
              </select>
            </label>
            <div className="nutrition-editor-grid">
              {Object.entries(nutritionLabels).map(([key, label]) => (
                <label key={key}>
                  {label}
                  {key === 'calories' ? '' : ', г'}
                  <input
                    type="number"
                    min={0}
                    max={100000}
                    step="any"
                    value={value.nutrition![key as keyof typeof nutritionLabels] ?? ''}
                    onChange={(e) =>
                      onChange({
                        nutrition: {
                          ...value.nutrition!,
                          [key]: e.target.value === '' ? null : Number(e.target.value),
                        },
                      })
                    }
                  />
                </label>
              ))}
            </div>
            <p className="field-hint">
              Оставьте неизвестные значения пустыми. Используйте данные рецептуры или
              подтверждённого источника.
            </p>
          </>
        )}
      </fieldset>
      {(value.option_groups ?? []).map((group, index) => (
        <fieldset key={group.id}>
          <legend>Правила выбора: {group.name}</legend>
          <label>
            Название группы
            <input
              maxLength={80}
              required
              value={group.name}
              onChange={(e) =>
                onChange({
                  option_groups: value.option_groups!.map((g, i) =>
                    i === index ? { ...g, name: e.target.value } : g,
                  ),
                })
              }
            />
          </label>
          <div className="form-row">
            {(['min_selected', 'max_selected'] as const).map((key) => (
              <label key={key}>
                {key === 'min_selected' ? 'Минимум вариантов' : 'Максимум вариантов'}
                <input
                  type="number"
                  min={0}
                  max={group.option_ids.length}
                  required
                  value={group[key]}
                  onChange={(e) =>
                    onChange({
                      option_groups: value.option_groups!.map((g, i) =>
                        i === index ? { ...g, [key]: Number(e.target.value) } : g,
                      ),
                    })
                  }
                />
              </label>
            ))}
          </div>
          <p className="field-hint">
            {group.option_ids
              .map((id) => value.options.find((o) => o.id === id)?.label)
              .filter(Boolean)
              .join(', ')}
          </p>
          <button
            className="button secondary small"
            type="button"
            onClick={() =>
              onChange({ option_groups: value.option_groups!.filter((_, i) => i !== index) })
            }
          >
            Снять ограничения группы
          </button>
        </fieldset>
      ))}
    </>
  );
}
