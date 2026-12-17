ALTER TABLE wishlist_item ADD COLUMN IF NOT EXISTS position double precision NOT NULL DEFAULT 0;
UPDATE wishlist_item SET position = extract(epoch FROM created_at) WHERE position = 0;
CREATE INDEX IF NOT EXISTS wishlist_item_position_idx ON wishlist_item (wishlist_id, position);
