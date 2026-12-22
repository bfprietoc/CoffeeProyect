-- 015: snapshot del comprador en la orden.
-- La orden es un registro histórico: el nombre/correo del usuario pueden
-- cambiar (o el usuario puede desaparecer). Se copia al crear la orden y
-- se rellena en órdenes históricas desde users.
ALTER TABLE orders ADD COLUMN customer_name TEXT;
ALTER TABLE orders ADD COLUMN customer_email TEXT;

UPDATE orders o
SET customer_name = u.name,
    customer_email = u.email
FROM users u
WHERE o.user_id = u.id
  AND o.customer_name IS NULL;