-- Canonical content is business-wide; products/toppings remain store offers with stable IDs.
CREATE TABLE menu_products (
 id bigserial PRIMARY KEY,
 content jsonb NOT NULL CHECK(jsonb_typeof(content)='object'),
 review_required boolean NOT NULL DEFAULT false,
 origin_stores jsonb NOT NULL DEFAULT '[]'
);
ALTER TABLE products ADD COLUMN catalog_product_id bigint REFERENCES menu_products(id) ON DELETE CASCADE;
CREATE UNIQUE INDEX products_catalog_store ON products(store_id,catalog_product_id);
CREATE TEMP TABLE catalog_product_seed ON COMMIT DROP AS
 SELECT p.id,p.store_id,
   to_jsonb(p)-'id'-'store_id'-'available'-'topping_id'-'catalog_product_id' ||
   jsonb_build_object('options',COALESCE((SELECT jsonb_agg(o-'available' ORDER BY ordinal)
     FROM jsonb_array_elements(p.options) WITH ORDINALITY x(o,ordinal)
     WHERE COALESCE((o->>'topping_id')::bigint,0)=0),'[]')) AS content
 FROM products p WHERE topping_id IS NULL;
-- Do not merge duplicate offers within the same store or guess across different recipes/prices.
ALTER TABLE catalog_product_seed ADD COLUMN occurrence bigint;
UPDATE catalog_product_seed s SET occurrence=r.n FROM
 (SELECT id,row_number() OVER(PARTITION BY store_id,content ORDER BY id) n FROM catalog_product_seed) r WHERE r.id=s.id;
INSERT INTO menu_products(id,content,origin_stores)
 SELECT min(id),content,jsonb_agg(store_id ORDER BY store_id) FROM catalog_product_seed GROUP BY content,occurrence;
UPDATE products p SET catalog_product_id=c.id FROM catalog_product_seed s JOIN menu_products c ON c.content=s.content
 WHERE p.id=s.id AND c.id=(SELECT min(s2.id) FROM catalog_product_seed s2 WHERE s2.content=s.content AND s2.occurrence=s.occurrence);
UPDATE menu_products p SET review_required=true WHERE EXISTS(
 SELECT 1 FROM menu_products other WHERE other.id<>p.id AND
 (lower(other.content->>'name')=lower(p.content->>'name') OR
  (p.content->>'image' LIKE '/images/menu/%' AND other.content->>'image'=p.content->>'image')));
SELECT setval(pg_get_serial_sequence('menu_products','id'),COALESCE(max(id),1),max(id) IS NOT NULL) FROM menu_products;

CREATE TABLE menu_toppings (
 id bigserial PRIMARY KEY,
 content jsonb NOT NULL CHECK(jsonb_typeof(content)='object'),
 review_required boolean NOT NULL DEFAULT false,
 origin_stores jsonb NOT NULL DEFAULT '[]'
);
ALTER TABLE toppings ADD COLUMN catalog_topping_id bigint REFERENCES menu_toppings(id);
CREATE UNIQUE INDEX toppings_catalog_store ON toppings(store_id,catalog_topping_id);
CREATE TABLE menu_topping_products (
 topping_id bigint NOT NULL REFERENCES menu_toppings(id) ON DELETE CASCADE,
 product_id bigint NOT NULL REFERENCES menu_products(id) ON DELETE CASCADE,
 PRIMARY KEY(topping_id,product_id)
);
CREATE TEMP TABLE catalog_topping_seed ON COMMIT DROP AS
 SELECT t.id,t.store_id,to_jsonb(t)-'id'-'store_id'-'available'-'standalone_product_id'-'catalog_topping_id' ||
 jsonb_build_object('product_ids',COALESCE((SELECT jsonb_agg(p.catalog_product_id ORDER BY p.catalog_product_id)
 FROM product_toppings pt JOIN products p ON p.id=pt.product_id WHERE pt.topping_id=t.id),'[]')) AS content
 FROM toppings t;
-- Keep topping identities separate unless both content and exact assignments match.
ALTER TABLE catalog_topping_seed ADD COLUMN occurrence bigint;
UPDATE catalog_topping_seed s SET occurrence=r.n FROM
 (SELECT id,row_number() OVER(PARTITION BY store_id,content ORDER BY id) n FROM catalog_topping_seed) r WHERE r.id=s.id;
INSERT INTO menu_toppings(id,content,origin_stores)
 SELECT min(id),content-'product_ids',jsonb_agg(store_id ORDER BY store_id) FROM catalog_topping_seed GROUP BY content,occurrence;
UPDATE toppings t SET catalog_topping_id=(SELECT min(s2.id) FROM catalog_topping_seed s2 WHERE s2.content=s.content AND s2.occurrence=s.occurrence)
 FROM catalog_topping_seed s WHERE s.id=t.id;
INSERT INTO menu_topping_products SELECT DISTINCT t.catalog_topping_id,p.catalog_product_id
 FROM product_toppings pt JOIN toppings t ON t.id=pt.topping_id JOIN products p ON p.id=pt.product_id;
UPDATE menu_toppings t SET review_required=true WHERE EXISTS(
 SELECT 1 FROM menu_toppings other WHERE other.id<>t.id AND lower(other.content->>'name')=lower(t.content->>'name'));
SELECT setval(pg_get_serial_sequence('menu_toppings','id'),COALESCE(max(id),1),max(id) IS NOT NULL) FROM menu_toppings;
CREATE TABLE business_catalog_state(id integer PRIMARY KEY CHECK(id=1), initialized boolean NOT NULL DEFAULT false);
INSERT INTO business_catalog_state(id) VALUES(1);
