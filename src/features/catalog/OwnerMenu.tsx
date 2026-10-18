import { useCallback, useMemo, useState } from 'react';
import { api } from '@/shared/api/client';
import { usePolling } from '@/shared/hooks/usePolling';
import { StaffStoreContext } from '@/features/auth/storeContext';
import { useOwnerDraft, useOwnerWorkspace } from '@/features/owner/ownerContext';
import { Notice } from '@/shared/ui/Feedback';
import { FoodImage } from '@/shared/ui/FoodImage';
import { rub } from '@/shared/lib/format';
import { type Product } from '@/shared/api/types';
import { ProductEditor } from './ProductEditor';
import { DeleteProductDialog } from './DeleteProductDialog';
import { ToppingsPanel } from './ToppingsPanel';
import './ownerMenu.css';

type Master = Product & { review_required: boolean; origin_stores: number[] };
const request: typeof api = (path, options) =>
  api(path.replace(/^\/kitchen\//, '/owner/menu/'), options);

export function OwnerMenu() {
  const { stores } = useOwnerWorkspace();
  const load = useCallback(
    (signal: AbortSignal) => api<{ products: Master[] }>('/owner/menu', { signal }),
    [],
  );
  const q = usePolling(load, 30000);
  const [editing, setEditing] = useState<Product | null>(null);
  const [deleting, setDeleting] = useState<Product | null>(null);
  const [search, setSearch] = useState('');
  const [toppingDirty, setToppingDirty] = useState(false);
  const [notice, setNotice] = useState('');
  useOwnerDraft(!!editing || toppingDirty);
  const context = useMemo(() => ({ id: 0, role: 'catalog-owner', request }), []);
  const products = q.data?.products ?? [];
  const shown = products.filter((p) =>
    (p.name + ' ' + p.category).toLocaleLowerCase('ru').includes(search.toLocaleLowerCase('ru')),
  );
  function add() {
    setEditing({
      id: 0,
      name: '',
      description: '',
      price: 290,
      image: '/images/placeholder.svg',
      weight: '',
      category: 'Шаверма',
      available: false,
      sort_order: products.length + 1,
      ingredients: '',
      allergens: '',
      options: [],
      option_groups: [],
      nutrition: null,
    });
  }
  return (
    <StaffStoreContext.Provider value={context}>
      <section className="owner-catalog">
        <div className="section-top">
          <div>
            <h1 id="owner-menu-heading" tabIndex={-1}>
              Общее меню
            </h1>
            <p>
              Для всего бизнеса · единые цены, состав и фотографии. Кухни управляют только
              доступностью.
            </p>
          </div>
          {!editing && (
            <button className="button" onClick={add}>
              Добавить товар
            </button>
          )}
        </div>
        <p className="muted">
          Изменения применяются ко всем точкам. Новые товары и добавки изначально недоступны:
          включите их в стоп-листе нужной кухни.
        </p>
        {q.error && <Notice>Меню не обновилось. {q.error}</Notice>}
        {notice && <Notice kind="success">{notice}</Notice>}
        {!q.data && !q.error && <p role="status">Загружаем общее меню…</p>}
        {editing ? (
          <ProductEditor
            key={editing.id}
            product={editing}
            expired={() => location.reload()}
            done={() => {
              setEditing(null);
              q.refresh();
            }}
          />
        ) : (
          <>
            <label>
              Найти товар
              <input type="search" value={search} onChange={(e) => setSearch(e.target.value)} />
            </label>
            {q.data && shown.length === 0 && <p>Товары не найдены.</p>}
            <div className="owner-catalog-list">
              {shown.map((p) => (
                <article className="owner-catalog-row" key={p.id}>
                  <FoodImage src={p.image} alt={p.name} />
                  <div>
                    <h2>{p.name}</h2>
                    <p>
                      {p.category} · {rub(p.price)}
                      {p.weight && ' / ' + p.weight}
                    </p>
                    {p.review_required && (
                      <Notice kind="warning">
                        Есть разные версии этого товара в прежних меню. Исходные точки:{' '}
                        {p.origin_stores
                          .map(
                            (id) =>
                              stores?.find((s) => s.id === id)?.settings.address || `Точка №${id}`,
                          )
                          .join(', ')}
                        . Проверьте цену, состав и опции. Сохранение подтвердит эту версию для всех
                        точек; ненужную версию можно удалить.
                      </Notice>
                    )}
                  </div>
                  <div className="form-actions">
                    <button
                      className="button secondary"
                      onClick={() => {
                        const { review_required, origin_stores, ...product } = p;
                        setEditing(product);
                      }}
                    >
                      Изменить
                    </button>
                    <button
                      className="button secondary text-error"
                      aria-label={'Удалить товар ' + p.name}
                      onClick={() => setDeleting(p)}
                    >
                      Удалить
                    </button>
                  </div>
                </article>
              ))}
            </div>
          </>
        )}
        {!editing && (
          <ToppingsPanel products={products} saved={q.refresh} onDirty={setToppingDirty} />
        )}
        {deleting && (
          <DeleteProductDialog
            product={deleting}
            close={() => setDeleting(null)}
            expired={() => location.reload()}
            deleted={() => {
              setNotice('Товар удалён из всех точек.');
              setDeleting(null);
              q.refresh();
            }}
          />
        )}
      </section>
    </StaffStoreContext.Provider>
  );
}
