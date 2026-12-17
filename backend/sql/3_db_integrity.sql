-- 3_db_integrity.sql — DB integrity hardening (2026-12-16)
--
-- 1. Clean orphan rows in FK-safe order: product -> image -> file.
-- 2. Add foreign keys for the core relations with deliberate ON DELETE
--    actions (CASCADE for ownership/subscriptions, SET NULL for optional
--    references, RESTRICT for product referenced by a wishlist item).
-- 3. Unique (wishlist_id, position) as DEFERRABLE INITIALLY DEFERRED so a
--    renumber inside a transaction may transiently swap positions.
-- 4. At most one default wishlist per user (partial unique index).
--
-- image.file_id is deliberately NOT a foreign key: the column is
-- polymorphic. For storage_type='postgres' it holds file.id, while for
-- remote_link / telegram_bot it holds an external URL or identifier. Only
-- storage_type='postgres' images own a row in file.
--
-- All statements run in one transaction; scripts/migrate.sh records this file
-- in schema_migrations only after a successful commit. The orphan cleanup is
-- destructive (the rows are unreachable garbage) — a backup must be taken
-- before applying on prod.
--
-- Rollback (does not restore deleted orphan rows; restore the backup for
-- that):
--   DROP INDEX IF EXISTS wishlist_one_default_per_user_idx;
--   ALTER TABLE wishlist_item DROP CONSTRAINT IF EXISTS wishlist_item_position_unique;
--   ALTER TABLE auth DROP CONSTRAINT IF EXISTS auth_user_id_fkey;
--   ALTER TABLE wishlist DROP CONSTRAINT IF EXISTS wishlist_user_id_fkey;
--   ALTER TABLE wishlist DROP CONSTRAINT IF EXISTS wishlist_image_id_fkey;
--   ALTER TABLE wishlist_item DROP CONSTRAINT IF EXISTS wishlist_item_wishlist_id_fkey;
--   ALTER TABLE wishlist_item DROP CONSTRAINT IF EXISTS wishlist_item_product_id_fkey;
--   ALTER TABLE wishlist_item DROP CONSTRAINT IF EXISTS wishlist_item_is_booked_by_fkey;
--   ALTER TABLE product DROP CONSTRAINT IF EXISTS product_image_id_fkey;
--   ALTER TABLE subscribe DROP CONSTRAINT IF EXISTS subscribe_user_id_fkey;
--   ALTER TABLE subscribe DROP CONSTRAINT IF EXISTS subscribe_wishlist_id_fkey;

BEGIN;

-- 1. Orphan cleanup ---------------------------------------------------------

DO $mig$
DECLARE
    v_products bigint;
    v_images   bigint;
    v_files    bigint;
BEGIN
    -- Products that no wishlist item references.
    DELETE FROM product p
     WHERE NOT EXISTS (SELECT 1 FROM wishlist_item wi WHERE wi.product_id = p.id);
    GET DIAGNOSTICS v_products = ROW_COUNT;

    -- Images that neither a product nor a wishlist avatar references.
    DELETE FROM image i
     WHERE NOT EXISTS (SELECT 1 FROM product p WHERE p.image_id = i.id)
       AND NOT EXISTS (SELECT 1 FROM wishlist w WHERE w.image_id = i.id);
    GET DIAGNOSTICS v_images = ROW_COUNT;

    -- Postgres-stored files that no postgres image references.
    DELETE FROM file f
     WHERE NOT EXISTS (
         SELECT 1 FROM image i
          WHERE i.storage_type = 'postgres' AND i.file_id = f.id
     );
    GET DIAGNOSTICS v_files = ROW_COUNT;

    RAISE NOTICE '3_db_integrity cleanup: orphan_products_deleted=%, orphan_images_deleted=%, orphan_files_deleted=%',
        v_products, v_images, v_files;
END
$mig$;

-- 2. Foreign keys -----------------------------------------------------------

-- Ownership: auth/user/wishlist/subscriptions follow their owner.
ALTER TABLE auth
    ADD CONSTRAINT auth_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;

ALTER TABLE wishlist
    ADD CONSTRAINT wishlist_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;

-- Optional avatar: deleting the image must not delete the wishlist.
ALTER TABLE wishlist
    ADD CONSTRAINT wishlist_image_id_fkey
    FOREIGN KEY (image_id) REFERENCES image (id) ON DELETE SET NULL;

-- Items belong to the wishlist and are removed with it.
ALTER TABLE wishlist_item
    ADD CONSTRAINT wishlist_item_wishlist_id_fkey
    FOREIGN KEY (wishlist_id) REFERENCES wishlist (id) ON DELETE CASCADE;

-- A product that still has items must not be deleted (the app deletes the
-- item first, then the product in the same transaction).
ALTER TABLE wishlist_item
    ADD CONSTRAINT wishlist_item_product_id_fkey
    FOREIGN KEY (product_id) REFERENCES product (id) ON DELETE RESTRICT;

-- Booking is an optional user reference.
ALTER TABLE wishlist_item
    ADD CONSTRAINT wishlist_item_is_booked_by_fkey
    FOREIGN KEY (is_booked_by) REFERENCES users (id) ON DELETE SET NULL;

-- Optional product photo.
ALTER TABLE product
    ADD CONSTRAINT product_image_id_fkey
    FOREIGN KEY (image_id) REFERENCES image (id) ON DELETE SET NULL;

-- Subscriptions follow the user and the wishlist.
ALTER TABLE subscribe
    ADD CONSTRAINT subscribe_user_id_fkey
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE;

ALTER TABLE subscribe
    ADD CONSTRAINT subscribe_wishlist_id_fkey
    FOREIGN KEY (wishlist_id) REFERENCES wishlist (id) ON DELETE CASCADE;

-- No FK on image.file_id on purpose: polymorphic (file.id vs external URL).
COMMENT ON COLUMN image.file_id IS
    'Polymorphic reference: file.id when storage_type=postgres, external URL/id otherwise. Intentionally no FK.';

-- 3. Unique item position --------------------------------------------------

-- Deferrable so RenumberWishlistItems (single UPDATE with ROW_NUMBER) and a
-- following position update inside one transaction can transiently move
-- positions; uniqueness is checked at COMMIT.
ALTER TABLE wishlist_item
    ADD CONSTRAINT wishlist_item_position_unique
    UNIQUE (wishlist_id, position) DEFERRABLE INITIALLY DEFERRED;

-- 4. One default wishlist per user -----------------------------------------

CREATE UNIQUE INDEX wishlist_one_default_per_user_idx
    ON wishlist (user_id) WHERE is_default;

COMMIT;
