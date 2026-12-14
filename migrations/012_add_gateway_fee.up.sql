-- Recargo de pasarela (Wompi): costo de la comisión que Wompi descuenta de la
-- consignación, pasado al monto cobrado por el canal wompi para que el neto
-- del comercio sea el subtotal del catálogo.
-- Cálculo (server-side): gross = ceil((subtotal + fixed) / (1 - pct/100));
-- gateway_fee_cents = gross - subtotal. Default 0 = sin recargo (canal manual
-- y órdenes históricas).
ALTER TABLE orders ADD COLUMN gateway_fee_cents BIGINT NOT NULL DEFAULT 0;