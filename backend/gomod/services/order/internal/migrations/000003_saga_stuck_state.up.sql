-- Allow STUCK state on orders.order_sagas when compensation retries exceed max_attempts
SET search_path TO orders, public;

ALTER TABLE orders.order_sagas
    DROP CONSTRAINT IF EXISTS chk_saga_state;

ALTER TABLE orders.order_sagas
    ADD CONSTRAINT chk_saga_state CHECK (state IN ('STARTED', 'COMPENSATING', 'CONFIRMED', 'FAILED', 'STUCK'));
