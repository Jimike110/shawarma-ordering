-- Transactional, store-scoped change hints. They contain no customer content.
CREATE TABLE store_revisions (
 store_id bigint PRIMARY KEY REFERENCES stores(id) ON DELETE CASCADE,
 menu_revision bigint NOT NULL DEFAULT 1,
 orders_revision bigint NOT NULL DEFAULT 1
);
INSERT INTO store_revisions(store_id) SELECT id FROM stores;

CREATE FUNCTION initialize_store_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN INSERT INTO store_revisions(store_id) VALUES(NEW.id); RETURN NEW; END $$;
CREATE TRIGGER store_revision_insert AFTER INSERT ON stores FOR EACH ROW EXECUTE FUNCTION initialize_store_revision();

CREATE FUNCTION advance_store_revision() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE sid bigint;
BEGIN
 IF TG_OP='DELETE' THEN sid=OLD.store_id; ELSE sid=NEW.store_id; END IF;
 IF TG_ARGV[0]='orders' THEN
  UPDATE store_revisions SET orders_revision=orders_revision+1 WHERE store_id=sid;
 ELSE
  UPDATE store_revisions SET menu_revision=menu_revision+1 WHERE store_id=sid;
 END IF;
 RETURN NULL;
END $$;
CREATE TRIGGER products_revision AFTER INSERT OR UPDATE OR DELETE ON products FOR EACH ROW EXECUTE FUNCTION advance_store_revision('menu');
CREATE TRIGGER toppings_revision AFTER INSERT OR UPDATE OR DELETE ON toppings FOR EACH ROW EXECUTE FUNCTION advance_store_revision('menu');
CREATE TRIGGER orders_revision AFTER INSERT OR UPDATE OR DELETE ON orders FOR EACH ROW EXECUTE FUNCTION advance_store_revision('orders');

CREATE FUNCTION advance_settings_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN UPDATE store_revisions SET menu_revision=menu_revision+1 WHERE store_id=NEW.id; RETURN NULL; END $$;
CREATE TRIGGER settings_revision AFTER UPDATE ON settings FOR EACH ROW EXECUTE FUNCTION advance_settings_revision();
CREATE TRIGGER store_lifecycle_revision AFTER UPDATE ON stores FOR EACH ROW EXECUTE FUNCTION advance_settings_revision();

CREATE FUNCTION advance_privacy_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM store_id FROM store_revisions ORDER BY store_id FOR UPDATE;
 UPDATE store_revisions SET menu_revision=menu_revision+1;
 RETURN NULL;
END $$;
CREATE TRIGGER privacy_publication_revision AFTER UPDATE ON privacy_settings FOR EACH ROW
 WHEN (OLD.current_version IS DISTINCT FROM NEW.current_version) EXECUTE FUNCTION advance_privacy_revision();
