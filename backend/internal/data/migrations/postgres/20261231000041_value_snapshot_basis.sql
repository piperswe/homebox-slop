-- +goose Up
-- Totals now use the purchase price of an item without a market estimate.
-- Existing points are kept as they were recorded. Automatic ones held only
-- estimates, so that part of their total is known; for imported ones it is not.
ALTER TABLE value_snapshots ADD COLUMN estimated double precision;
ALTER TABLE value_snapshots ADD COLUMN includes_purchase_prices boolean NOT NULL DEFAULT false;
UPDATE value_snapshots SET estimated = total WHERE automatic = true;

-- +goose Down
-- Without these columns nothing tells that a point includes purchase prices. Keep
-- it as a fixed point, or upgrading again would take it for estimates only.
UPDATE value_snapshots SET automatic = false WHERE includes_purchase_prices = true;
ALTER TABLE value_snapshots DROP COLUMN includes_purchase_prices;
ALTER TABLE value_snapshots DROP COLUMN estimated;
