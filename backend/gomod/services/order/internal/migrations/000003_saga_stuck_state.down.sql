-- Revert chk_saga_state on orders.order_sagas
SET search_path TO orders, public;

ALTER TABLE orders.order_sagas
    DROP CONSTRAINT IF EXISTS chk_saga_state;

ALTER TABLE orders.order_sagas
    ADD CONSTRAINT chk_saga_state CHECK (state IN ('STARTED', 'COMPENSATING', 'CONFIRMED', 'FAILED'));
