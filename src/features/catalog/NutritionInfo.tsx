import { type Nutrition } from '@/shared/api/types';
import './nutrition.css';

export const nutritionLabels = {
  calories: 'ккал',
  proteins: 'Белки',
  fats: 'Жиры',
  carbohydrates: 'Углеводы',
};
export const nutritionBasis = { '100g': 'На 100 г', '100ml': 'На 100 мл', portion: 'На порцию' };

export function NutritionInfo({ value }: { value?: Nutrition | null }) {
  if (
    !value ||
    Object.keys(nutritionLabels).every((key) => value[key as keyof typeof nutritionLabels] == null)
  )
    return null;
  return (
    <section className="nutrition-info" aria-label="Пищевая ценность">
      <h3>
        Пищевая ценность <small>{nutritionBasis[value.basis]}</small>
      </h3>
      <dl>
        {Object.entries(nutritionLabels).map(([key, label]) => {
          const amount = value[key as keyof typeof nutritionLabels];
          return (
            <div key={key}>
              <dt>{label}</dt>
              <dd>
                {amount == null
                  ? '—'
                  : amount.toLocaleString('ru-RU') + (key === 'calories' ? '' : ' г')}
              </dd>
            </div>
          );
        })}
      </dl>
    </section>
  );
}
