-- Deterministic development seed data
INSERT INTO outlets (code, name, api_token)
VALUES ('OUTLET-001', 'Demo Outlet', 'test-token-001')
ON CONFLICT (code) DO UPDATE
SET name = EXCLUDED.name,
    api_token = EXCLUDED.api_token,
    updated_at = NOW();

WITH outlet_row AS (
    SELECT id FROM outlets WHERE code = 'OUTLET-001'
)
INSERT INTO bills (bill_id, outlet_id, customer_name, amount, status)
SELECT 'BILL-001', id, 'Customer One', 60000, 'UNPAID' FROM outlet_row
UNION ALL
SELECT 'BILL-002', id, 'Customer Two', 60000, 'UNPAID' FROM outlet_row
ON CONFLICT (bill_id) DO NOTHING;
