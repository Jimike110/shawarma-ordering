ALTER TABLE products ADD COLUMN nutrition jsonb;
ALTER TABLE products ADD COLUMN option_groups jsonb NOT NULL DEFAULT '[]';
ALTER TABLE products ADD CONSTRAINT products_nutrition_object CHECK (nutrition IS NULL OR jsonb_typeof(nutrition)='object');
ALTER TABLE products ADD CONSTRAINT products_option_groups_array CHECK (jsonb_typeof(option_groups)='array');

-- Explicit source identity makes reviewed imports repeatable without matching names.
-- Copies between stores intentionally receive no source binding.
CREATE TABLE menu_product_sources (
 store_id bigint NOT NULL REFERENCES stores(id),
 source text NOT NULL,
 external_id text NOT NULL,
 product_id bigint NOT NULL,
 PRIMARY KEY(store_id,source,external_id),
 UNIQUE(store_id,source,product_id),
 FOREIGN KEY(product_id,store_id) REFERENCES products(id,store_id) ON DELETE CASCADE
);

CREATE TABLE menu_import_runs (
 store_id bigint NOT NULL REFERENCES stores(id),
 source text NOT NULL,
 snapshot_hash text NOT NULL,
 applied_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(store_id,source,snapshot_hash)
);
