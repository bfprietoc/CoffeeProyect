-- ============================================================================
-- seed_dev_cleanup.sql — borra ÚNICAMENTE los datos de migrations/seed_dev.sql.
-- No toca producers/farms/coffees (seed.sql) ni usuarios reales.
--
-- Uso:
--   docker compose exec -T postgres psql -U coffee -d coffeedb < migrations/seed_dev_cleanup.sql
-- ============================================================================

BEGIN;

DELETE FROM order_items WHERE order_id::text LIKE 'd0000000-%';
DELETE FROM orders      WHERE id::text      LIKE 'd0000000-%';
DELETE FROM addresses   WHERE id::text      LIKE 'd0000000-%';
DELETE FROM users       WHERE id::text      LIKE 'd0000000-%';

COMMIT;

SELECT
  (SELECT count(*) FROM users  WHERE id::text LIKE 'd0000000-%') AS users_rest,
  (SELECT count(*) FROM orders WHERE id::text LIKE 'd0000000-%') AS orders_rest;