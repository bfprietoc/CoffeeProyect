-- Canal de pago de la orden (PRODUCTION_PLAN Fase 5):
--   'wompi'           → pagada en línea vía Wompi (webhook confirma)
--   'manual_whatsapp' → el cliente coordina el pago con el tostador por
--                       WhatsApp; el admin marca pagada. TTL del sweeper
--                       más largo (24 h vs 120 min) para dar margen.
ALTER TABLE orders
    ADD COLUMN payment_channel VARCHAR(20) NOT NULL DEFAULT 'manual_whatsapp'
        CHECK (payment_channel IN ('wompi', 'manual_whatsapp'));

-- Las órdenes existentes son del flujo manual (Wompi venía desactivado).
UPDATE orders SET payment_channel = 'manual_whatsapp' WHERE payment_channel IS NULL;