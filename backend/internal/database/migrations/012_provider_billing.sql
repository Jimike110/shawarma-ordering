-- Billing is opt-in. Migration never changes prices or reconstructs old earnings.
ALTER TABLE staff_accounts DROP CONSTRAINT staff_account_type;
ALTER TABLE staff_accounts ADD CONSTRAINT staff_account_type CHECK (
 (account_type='person' AND kitchen_store_id IS NULL) OR
 (account_type='provider' AND kitchen_store_id IS NULL AND NOT owner AND phone='' AND email='') OR
 (account_type='kitchen' AND kitchen_store_id IS NOT NULL AND NOT owner AND NOT password_required AND temporary_until IS NULL AND phone='' AND email='')
);
CREATE UNIQUE INDEX one_active_provider ON staff_accounts((true)) WHERE account_type='provider' AND active;
CREATE TABLE billing_config (
 id integer PRIMARY KEY CHECK(id=1), enabled boolean NOT NULL DEFAULT false,
 activated_at timestamptz, acknowledged_hash text, acknowledged_by bigint REFERENCES staff_accounts(id), acknowledged_at timestamptz
);
INSERT INTO billing_config(id) VALUES(1);
CREATE TABLE billing_rates (
 id bigserial PRIMARY KEY, product_id bigint REFERENCES menu_products(id) ON DELETE SET NULL,
 topping_id bigint REFERENCES menu_toppings(id) ON DELETE SET NULL,
 product_name text NOT NULL, rate integer NOT NULL CHECK(rate>=0), actor_id bigint REFERENCES staff_accounts(id),
 created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX billing_rates_current ON billing_rates(product_id,id DESC);
CREATE INDEX billing_rates_topping ON billing_rates(topping_id,id DESC);
CREATE TABLE billing_orders (
 id bigserial PRIMARY KEY, order_id bigint UNIQUE REFERENCES orders(id) ON DELETE CASCADE,
 number bigint NOT NULL, store_id bigint NOT NULL REFERENCES stores(id), address text NOT NULL,
 created_at timestamptz NOT NULL, status text NOT NULL, completed_at timestamptz,
 items jsonb NOT NULL, expected bigint NOT NULL CHECK(expected>=0)
);
CREATE INDEX billing_orders_scope ON billing_orders(store_id,id DESC);
CREATE TABLE billing_statements (
 id bigserial PRIMARY KEY, week date UNIQUE NOT NULL, total bigint NOT NULL,
 issued_at timestamptz NOT NULL DEFAULT clock_timestamp(), actor_id bigint REFERENCES staff_accounts(id)
);
CREATE TABLE billing_entries (
 id bigserial PRIMARY KEY, kind text NOT NULL CHECK(kind IN ('accrual','adjustment','payment','reversal')),
 amount bigint NOT NULL, store_id bigint REFERENCES stores(id),
 billing_order_id bigint REFERENCES billing_orders(id) ON DELETE SET NULL,
 statement_id bigint REFERENCES billing_statements(id), related_entry_id bigint REFERENCES billing_entries(id),
 reason text NOT NULL DEFAULT '', actor_id bigint REFERENCES staff_accounts(id),
 posted_at timestamptz NOT NULL DEFAULT clock_timestamp(),
 week date NOT NULL DEFAULT date_trunc('week',clock_timestamp() AT TIME ZONE 'Europe/Moscow')::date
);
CREATE UNIQUE INDEX billing_accrual_once ON billing_entries(billing_order_id) WHERE kind='accrual';
CREATE INDEX billing_entries_order ON billing_entries(billing_order_id);
CREATE INDEX billing_entries_period ON billing_entries(week,store_id,id);
CREATE TABLE billing_adjustments (
 id bigserial PRIMARY KEY, billing_order_id bigint REFERENCES billing_orders(id) ON DELETE SET NULL,
 related_statement_id bigint REFERENCES billing_statements(id), store_id bigint NOT NULL REFERENCES stores(id),
 line integer, quantity integer, amount bigint NOT NULL CHECK(amount<>0),
 reason text NOT NULL CHECK(reason IN ('refund','mistake','test','other')),
 state text NOT NULL DEFAULT 'pending' CHECK(state IN ('pending','approved','rejected')),
 requested_by bigint REFERENCES staff_accounts(id), decided_by bigint REFERENCES staff_accounts(id),
 entry_id bigint REFERENCES billing_entries(id), created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE TABLE billing_payments (
 id bigserial PRIMARY KEY, amount bigint NOT NULL CHECK(amount>0), paid_on date NOT NULL,
 reference text NOT NULL DEFAULT '', state text NOT NULL DEFAULT 'reported' CHECK(state IN ('reported','confirmed','reversed','rejected')),
 reported_by bigint REFERENCES staff_accounts(id), confirmed_by bigint REFERENCES staff_accounts(id),
 entry_id bigint REFERENCES billing_entries(id), created_at timestamptz NOT NULL DEFAULT clock_timestamp()
);
CREATE UNIQUE INDEX billing_payment_reference ON billing_payments(lower(reference)) WHERE reference<>'';
CREATE TABLE billing_allocations (
 payment_id bigint NOT NULL REFERENCES billing_payments(id), statement_id bigint NOT NULL REFERENCES billing_statements(id),
 amount bigint NOT NULL CHECK(amount>0), PRIMARY KEY(payment_id,statement_id)
);
CREATE TABLE billing_actions (
 actor_id bigint NOT NULL REFERENCES staff_accounts(id), key text NOT NULL, fingerprint text NOT NULL,
 result jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT clock_timestamp(), PRIMARY KEY(actor_id,key)
);
CREATE TABLE billing_product_archive (
 store_id bigint NOT NULL REFERENCES stores(id), week date NOT NULL, name text NOT NULL, rate integer NOT NULL,
 quantity bigint NOT NULL, earned bigint NOT NULL, PRIMARY KEY(store_id,week,name,rate)
);

-- Only safe billing fields are copied; never copy receipt tokens, names, notes or options.
CREATE FUNCTION billing_snapshot_order() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE lines jsonb; expected_amount bigint;
BEGIN
 IF NOT (SELECT enabled FROM billing_config WHERE id=1) THEN RETURN NEW; END IF;
 SELECT jsonb_agg(jsonb_build_object('name',i->>'name','quantity',(i->>'quantity')::integer,
   'price',(i->>'price')::integer,'rate',COALESCE(r.rate,0),'rate_version',COALESCE(r.id,0),
   'product_id',p.catalog_product_id) ORDER BY n),
   COALESCE(sum((i->>'quantity')::bigint*COALESCE(r.rate,0)*100),0)
 INTO lines,expected_amount
 FROM jsonb_array_elements(NEW.items) WITH ORDINALITY x(i,n)
 LEFT JOIN products p ON p.id=(i->>'product_id')::bigint AND p.store_id=NEW.store_id
 LEFT JOIN toppings t ON t.id=p.topping_id AND t.store_id=NEW.store_id
 LEFT JOIN LATERAL (SELECT id,rate FROM billing_rates WHERE product_id=p.catalog_product_id OR topping_id=t.catalog_topping_id ORDER BY id DESC LIMIT 1) r ON true;
 INSERT INTO billing_orders(order_id,number,store_id,address,created_at,status,items,expected)
 VALUES(NEW.id,NEW.number,NEW.store_id,COALESCE(NEW.shop->>'address',''),NEW.created_at,NEW.status,COALESCE(lines,'[]'),expected_amount);
 RETURN NEW;
END $$;
CREATE TRIGGER billing_order_snapshot AFTER INSERT ON orders FOR EACH ROW EXECUTE FUNCTION billing_snapshot_order();

CREATE FUNCTION billing_complete_order() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE b billing_orders; posted timestamptz;
BEGIN
 IF NEW.status=OLD.status THEN RETURN NEW; END IF;
 IF NOT EXISTS(SELECT 1 FROM billing_orders WHERE order_id=NEW.id) THEN RETURN NEW; END IF;
 -- Same lock as statement issuance. Timestamp is taken AFTER acquiring it, so a delayed
 -- completion cannot insert into an already issued past week.
 PERFORM pg_advisory_xact_lock(184030);
 posted:=clock_timestamp();
 UPDATE billing_orders SET status=NEW.status,completed_at=CASE WHEN NEW.status='completed' THEN posted ELSE NULL END
 WHERE order_id=NEW.id RETURNING * INTO b;
 IF NEW.status='completed' THEN
  INSERT INTO billing_entries(kind,amount,store_id,billing_order_id,posted_at,week)
  VALUES('accrual',b.expected,b.store_id,b.id,posted,date_trunc('week',posted AT TIME ZONE 'Europe/Moscow')::date)
  ON CONFLICT DO NOTHING;
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER billing_order_complete AFTER UPDATE OF status ON orders FOR EACH ROW EXECUTE FUNCTION billing_complete_order();

CREATE FUNCTION billing_expire_order() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE b billing_orders;
BEGIN
 SELECT * INTO b FROM billing_orders WHERE order_id=OLD.id;
 IF FOUND AND b.status='completed' THEN
  INSERT INTO billing_product_archive(store_id,week,name,rate,quantity,earned)
  SELECT b.store_id,date_trunc('week',b.completed_at AT TIME ZONE 'Europe/Moscow')::date,i->>'name',(i->>'rate')::integer,
    sum((i->>'quantity')::bigint),sum((i->>'quantity')::bigint*(i->>'rate')::bigint*100)
  FROM jsonb_array_elements(b.items) i GROUP BY 3,4
  ON CONFLICT(store_id,week,name,rate) DO UPDATE SET quantity=billing_product_archive.quantity+excluded.quantity,
    earned=billing_product_archive.earned+excluded.earned;
 END IF;
 RETURN OLD;
END $$;
CREATE TRIGGER billing_order_expire BEFORE DELETE ON orders FOR EACH ROW EXECUTE FUNCTION billing_expire_order();
