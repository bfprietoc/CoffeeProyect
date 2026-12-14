-- ============================================================================
-- seed_dev.sql — datos de DEMO para el entorno LOCAL (nunca producción).
--
-- Propósito: tener usuarios, direcciones y órdenes en TODOS los estados
-- posibles para ejercitar /admin, el sweeper, las pantallas de órdenes y los
-- e2e locales sin ensuciar la DB productiva.
--
-- Uso (contra la DB local de docker-compose, con migraciones + seed.sql ya
-- aplicados):
--   docker compose exec -T postgres psql -U coffee -d coffeedb < migrations/seed_dev.sql
--
-- Limpiar (idempotente, borra SOLO datos demo):
--   docker compose exec -T postgres psql -U coffee -d coffeedb < migrations/seed_dev_cleanup.sql
--
-- Credenciales de los usuarios demo:  demo1234  (bcrypt cost 10)
-- Emails siempre @demo.local → fáciles de identificar y purgar.
--
-- ⚠️ NO CORRER CONTRA WAKE-AGENT. Esta DB tiene órdenes de clientes reales.
-- ============================================================================

BEGIN;

-- ---------- usuarios demo ----------
INSERT INTO users (id, name, email, password_hash) VALUES
    ('d0000000-0000-0000-0000-0000000000a1', 'Ana Demo',    'ana@demo.local',    '$2a$10$v5XUeVTNCyJXw6nlMWycYued337yQGWc.bhBPW3sAO.4tpx0Ofie6'),
    ('d0000000-0000-0000-0000-0000000000a2', 'Luis Demo',   'luis@demo.local',   '$2a$10$v5XUeVTNCyJXw6nlMWycYued337yQGWc.bhBPW3sAO.4tpx0Ofie6'),
    ('d0000000-0000-0000-0000-0000000000a3', 'Caro Demo',   'caro@demo.local',   '$2a$10$v5XUeVTNCyJXw6nlMWycYued337yQGWc.bhBPW3sAO.4tpx0Ofie6')
ON CONFLICT (id) DO NOTHING;

-- ---------- direcciones demo ----------
INSERT INTO addresses (id, user_id, label, street, city, department, country, is_default) VALUES
    ('d0000000-0000-0000-0000-0000000000b1', 'd0000000-0000-0000-0000-0000000000a1', 'Casa',
     'Calle 12 # 4-56, Barrio Laureles', 'Medellín', 'Antioquia', 'CO', true),
    ('d0000000-0000-0000-0000-0000000000b2', 'd0000000-0000-0000-0000-0000000000a2', 'Oficina',
     'Carrera 7 # 71-21, Of. 304', 'Bogotá', 'Bogotá D.C.', 'CO', true),
    ('d0000000-0000-0000-0000-0000000000b3', 'd0000000-0000-0000-0000-0000000000a3', 'Casa',
     'Cl 45 # 25-63, Apto 502', 'Cali', 'Valle del Cauca', 'CO', true)
ON CONFLICT (id) DO NOTHING;

-- ---------- órdenes: un caso por combinación de estado ----------
-- (los cafés referencian los IDs reales de migrations/seed.sql)

-- 1. confirmed + pending  → la que el sweeper acaba de cancelar en prod; aquí
--    simula "creada, esperando pago" (candidata a expirar)
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c1', 'd0000000-0000-0000-0000-0000000000a1',
     'Calle 12 # 4-56, Barrio Laureles', 'Medellín', 'Antioquia',
     5500000, 'COP', 'confirmed', 'pending', now() - interval '2 hours')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c1', 'c1a2b3c4-0003-0003-0003-000000000003', 'Huila Natural Caturra', 1, 5500000)
ON CONFLICT DO NOTHING;

-- 2. confirmed + paid → pagada, aún sin preparar (la más común en prod)
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, payment_provider, paid_at, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c2', 'd0000000-0000-0000-0000-0000000000a2',
     'Carrera 7 # 71-21, Of. 304', 'Bogotá', 'Bogotá D.C.',
     17700000, 'COP', 'confirmed', 'paid', 'wompi', now() - interval '1 day', now() - interval '1 day')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c2', 'c1a2b3c4-0001-0001-0001-000000000001', 'El Paraíso 92', 1, 8500000),
    ('d0000000-0000-0000-0000-0000000000c2', 'c1a2b3c4-0003-0003-0003-000000000003', 'Huila Natural Caturra', 1, 5500000),
    ('d0000000-0000-0000-0000-0000000000c2', 'c1a2b3c4-0005-0005-0005-000000000005', 'Antioquia Dark Roast Blend', 1, 4800000)
ON CONFLICT DO NOTHING;

-- 3. processing + paid → el tostador la está preparando
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, payment_provider, paid_at, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c3', 'd0000000-0000-0000-0000-0000000000a3',
     'Cl 45 # 25-63, Apto 502', 'Cali', 'Valle del Cauca',
     9200000, 'COP', 'processing', 'paid', 'wompi', now() - interval '2 days', now() - interval '2 days')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c3', 'c1a2b3c4-0002-0002-0002-000000000002', 'Finca La Esperanza Wush Wush', 1, 9200000)
ON CONFLICT DO NOTHING;

-- 4. shipped + paid → en camino, con guía
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, payment_provider,
                    tracking_number, paid_at, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c4', 'd0000000-0000-0000-0000-0000000000a1',
     'Calle 12 # 4-56, Barrio Laureles', 'Medellín', 'Antioquia',
     22000000, 'COP', 'shipped', 'paid', 'wompi',
     'INT-78451234CO', now() - interval '4 days', now() - interval '5 days')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c4', 'c1a2b3c4-0004-0004-0004-000000000004', 'Nariño Honey Gesha', 2, 11000000)
ON CONFLICT DO NOTHING;

-- 5. delivered + paid → historia completa
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, payment_provider,
                    tracking_number, paid_at, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c5', 'd0000000-0000-0000-0000-0000000000a2',
     'Carrera 7 # 71-21, Of. 304', 'Bogotá', 'Bogotá D.C.',
     5500000, 'COP', 'delivered', 'paid', 'wompi',
     'INT-77321987CO', now() - interval '10 days', now() - interval '12 days')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c5', 'c1a2b3c4-0003-0003-0003-000000000003', 'Huila Natural Caturra', 1, 5500000)
ON CONFLICT DO NOTHING;

-- 6. cancelled (pago nunca concretado)
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c6', 'd0000000-0000-0000-0000-0000000000a3',
     'Cl 45 # 25-63, Apto 502', 'Cali', 'Valle del Cauca',
     8500000, 'COP', 'cancelled', 'pending', now() - interval '6 days')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c6', 'c1a2b3c4-0001-0001-0001-000000000001', 'El Paraíso 92', 1, 8500000)
ON CONFLICT DO NOTHING;

-- 7. confirmed + failed → pago rechazado, reintachable
INSERT INTO orders (id, user_id, shipping_street, shipping_city, shipping_department,
                    total_cents, currency, status, payment_status, payment_provider,
                    payment_reference, created_at)
VALUES
    ('d0000000-0000-0000-0000-0000000000c7', 'd0000000-0000-0000-0000-0000000000a1',
     'Calle 12 # 4-56, Barrio Laureles', 'Medellín', 'Antioquia',
     4800000, 'COP', 'confirmed', 'failed', 'wompi',
     'demo-failed-ref-0007', now() - interval '3 hours')
ON CONFLICT (id) DO NOTHING;
INSERT INTO order_items (order_id, coffee_id, coffee_name, quantity, unit_price_cents) VALUES
    ('d0000000-0000-0000-0000-0000000000c7', 'c1a2b3c4-0005-0005-0005-000000000005', 'Antioquia Dark Roast Blend', 1, 4800000)
ON CONFLICT DO NOTHING;

-- Canales de pago demo (badge en /admin): las órdenes pagadas/exitosas vía
-- Wompi; la pendiente y la cancelada vía canal manual (WhatsApp).
UPDATE orders SET payment_channel = 'wompi'
WHERE id IN (
    'd0000000-0000-0000-0000-0000000000c2',
    'd0000000-0000-0000-0000-0000000000c3',
    'd0000000-0000-0000-0000-0000000000c4',
    'd0000000-0000-0000-0000-0000000000c5',
    'd0000000-0000-0000-0000-0000000000c7'
);
-- c1 (pending) y c6 (cancelled) quedan con el default 'manual_whatsapp'.

COMMIT;

-- Resumen
SELECT status, payment_status, count(*)
FROM orders
WHERE id::text LIKE 'd0000000-%'
GROUP BY status, payment_status
ORDER BY status;