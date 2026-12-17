package postgres

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"testing"
	"time"

	productPkg "github.com/grulex/go-wishlist/pkg/product"
	"github.com/grulex/go-wishlist/pkg/txctx"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

// openTestDB connects to the database described by PG_HOST/PG_PORT/PG_USER/
// PG_PASSWORD/PG_DATABASE. Without PG_HOST the tests are skipped, so a plain
// `go test ./...` does not need a database.
func openTestDB(t *testing.T) *sqlx.DB {
	t.Helper()
	host := os.Getenv("PG_HOST")
	if host == "" {
		t.Skip("PG_HOST is not set; skipping PostgreSQL integration test")
	}
	port := os.Getenv("PG_PORT")
	if port == "" {
		port = "5432"
	}
	u := &url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(os.Getenv("PG_USER"), os.Getenv("PG_PASSWORD")),
		Host:   host + ":" + port,
		Path:   "/" + os.Getenv("PG_DATABASE"),
	}
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()

	db, err := sqlx.Open("pgx", u.String())
	if err != nil {
		t.Fatalf("open test db: %v", err)
	}
	if err = db.Ping(); err != nil {
		_ = db.Close()
		t.Fatalf("ping test db: %v", err)
	}
	return db
}

type fixture struct {
	t   *testing.T
	tx  *sqlx.Tx
	ctx context.Context
	ids int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := openTestDB(t)
	t.Cleanup(func() { _ = db.Close() })
	tx, err := db.BeginTxx(context.Background(), nil)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback() })
	return &fixture{
		t:   t,
		tx:  tx,
		ctx: txctx.WithTx(context.Background(), tx),
	}
}

func (f *fixture) id(prefix string) string {
	f.ids++
	return fmt.Sprintf("itest-%s-%d-%d", prefix, time.Now().UnixNano(), f.ids)
}

func (f *fixture) exec(query string, args ...interface{}) {
	f.t.Helper()
	if _, err := f.tx.ExecContext(f.ctx, query, args...); err != nil {
		f.t.Fatalf("exec %q: %v", query, err)
	}
}

func (f *fixture) user() string {
	id := f.id("u")
	f.exec(`INSERT INTO users (id, fullname, created_at) VALUES ($1, 'Test', NOW())`, id)
	return id
}

// wishlist creates a non-default wishlist (so tests never hit the one-default
// partial unique index). imageID may be empty.
func (f *fixture) wishlist(userID, imageID string) string {
	id := f.id("w")
	var img interface{}
	if imageID != "" {
		img = imageID
	}
	f.exec(`INSERT INTO wishlist (id, user_id, is_default, title, image_id, description, is_archived, created_at, updated_at)
	        VALUES ($1, $2, false, 'test', $3, '', false, NOW(), NOW())`, id, userID, img)
	return id
}

func (f *fixture) file() string {
	id := f.id("f")
	f.exec(`INSERT INTO file (id, content, created_at) VALUES ($1, $2, NOW())`, id, []byte("test"))
	return id
}

func (f *fixture) image(storageType, fileID string) string {
	id := f.id("i")
	f.exec(`INSERT INTO image (id, storage_type, file_id, width, height, hash, created_at, sizes)
	        VALUES ($1, $2, $3, 1, 1, NULL, NOW(), '[]'::jsonb)`, id, storageType, fileID)
	return id
}

func (f *fixture) product(imageID string) string {
	id := f.id("p")
	var img interface{}
	if imageID != "" {
		img = imageID
	}
	f.exec(`INSERT INTO product (id, title, image_id, description, url, created_at, updated_at)
	        VALUES ($1, 'test', $2, NULL, NULL, NOW(), NOW())`, id, img)
	return id
}

func (f *fixture) item(wishlistID, productID string, position float64) {
	f.exec(`INSERT INTO wishlist_item (wishlist_id, product_id, is_booking_available, is_booked_by, created_at, updated_at, position)
	        VALUES ($1, $2, true, NULL, NOW(), NOW(), $3)`, wishlistID, productID, position)
}

func (f *fixture) exists(table, id string) bool {
	f.t.Helper()
	if table == "wishlist_item" {
		var n int
		if err := f.tx.GetContext(f.ctx, &n, `SELECT count(*) FROM wishlist_item WHERE product_id = $1`, id); err != nil {
			f.t.Fatalf("count wishlist_item: %v", err)
		}
		return n > 0
	}
	var n int
	query := fmt.Sprintf(`SELECT count(*) FROM %s WHERE id = $1`, table)
	if err := f.tx.GetContext(f.ctx, &n, query, id); err != nil {
		f.t.Fatalf("count %s: %v", table, err)
	}
	return n > 0
}

func (f *fixture) deleteItem(wishlistID, productID string) error {
	f.t.Helper()
	tx := txctx.FromContext(f.ctx)
	if tx == nil {
		f.t.Fatalf("no tx in context")
	}
	return deleteWishlistItemAndCleanup(f.ctx, tx, wishlistPkg.ItemID{
		WishlistID: wishlistPkg.ID(wishlistID),
		ProductID:  productPkg.ID(productID),
	})
}

func TestDeleteWishlistItemCleansUnsharedGraph(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	w := f.wishlist(u, "")
	fl := f.file()
	img := f.image("postgres", fl)
	p := f.product(img)
	f.item(w, p, 1)

	if err := f.deleteItem(w, p); err != nil {
		t.Fatalf("delete: %v", err)
	}
	for _, check := range []struct{ table, id string }{
		{"wishlist_item", p}, {"product", p}, {"image", img}, {"file", fl},
	} {
		if f.exists(check.table, check.id) {
			t.Errorf("%s %s still exists after delete", check.table, check.id)
		}
	}
	if !f.exists("wishlist", w) || !f.exists("users", u) {
		t.Errorf("wishlist/user must not be deleted")
	}
}

func TestDeleteWishlistItemKeepsSharedImage(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	w1 := f.wishlist(u, "")
	w2 := f.wishlist(u, "")
	fl := f.file()
	img := f.image("postgres", fl)
	p1 := f.product(img)
	p2 := f.product(img) // copied product shares the image
	f.item(w1, p1, 1)
	f.item(w2, p2, 1)

	if err := f.deleteItem(w1, p1); err != nil {
		t.Fatalf("delete p1: %v", err)
	}
	if f.exists("product", p1) {
		t.Errorf("product p1 must be deleted")
	}
	if !f.exists("product", p2) {
		t.Errorf("product p2 must stay")
	}
	if !f.exists("image", img) {
		t.Errorf("shared image must stay while product p2 references it")
	}
	if !f.exists("file", fl) {
		t.Errorf("file of shared image must stay")
	}

	if err := f.deleteItem(w2, p2); err != nil {
		t.Fatalf("delete p2: %v", err)
	}
	if f.exists("image", img) || f.exists("file", fl) || f.exists("product", p2) {
		t.Errorf("image/file/product must be gone after last reference is deleted")
	}
}

func TestDeleteWishlistItemKeepsWishlistAvatarImage(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	fl := f.file()
	img := f.image("postgres", fl)
	w := f.wishlist(u, img) // image is also the wishlist avatar
	p := f.product(img)
	f.item(w, p, 1)

	if err := f.deleteItem(w, p); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if f.exists("product", p) {
		t.Errorf("product must be deleted")
	}
	if !f.exists("image", img) || !f.exists("file", fl) {
		t.Errorf("image/file referenced by wishlist avatar must stay")
	}
}

func TestDeleteWishlistItemKeepsProductWithOtherItem(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	w1 := f.wishlist(u, "")
	w2 := f.wishlist(u, "")
	fl := f.file()
	img := f.image("postgres", fl)
	p := f.product(img)
	f.item(w1, p, 1)
	f.item(w2, p, 1)

	if err := f.deleteItem(w1, p); err != nil {
		t.Fatalf("delete w1 item: %v", err)
	}
	if !f.exists("product", p) || !f.exists("image", img) || !f.exists("file", fl) {
		t.Errorf("product/image/file must stay while the second item references the product")
	}
	if !f.exists("wishlist_item", p) {
		t.Errorf("second item must stay")
	}

	if err := f.deleteItem(w2, p); err != nil {
		t.Fatalf("delete w2 item: %v", err)
	}
	if f.exists("product", p) || f.exists("image", img) || f.exists("file", fl) {
		t.Errorf("product/image/file must be deleted after the last item is removed")
	}
}

func TestDeleteMissingItemDoesNotCleanOrphanProduct(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	w := f.wishlist(u, "")
	fl := f.file()
	img := f.image("postgres", fl)
	p := f.product(img) // orphan product, no wishlist_item

	if err := f.deleteItem(w, p); err != nil {
		t.Fatalf("delete missing item: %v", err)
	}
	if !f.exists("product", p) || !f.exists("image", img) || !f.exists("file", fl) {
		t.Errorf("deleting a missing item must not touch unrelated product/image/file")
	}
}

func TestDeleteWishlistItemKeepsFileSharedByAnotherImage(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	w := f.wishlist(u, "")
	fl := f.file()
	img1 := f.image("postgres", fl)
	img2 := f.image("postgres", fl)
	p := f.product(img1)
	f.item(w, p, 1)

	if err := f.deleteItem(w, p); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if f.exists("image", img1) {
		t.Errorf("image1 must be deleted")
	}
	if !f.exists("image", img2) || !f.exists("file", fl) {
		t.Errorf("file must stay while another postgres image references it")
	}
}

func TestDeleteWishlistItemRemoteLinkImageHasNoFile(t *testing.T) {
	f := newFixture(t)
	u := f.user()
	w := f.wishlist(u, "")
	img := f.image("remote_link", "https://example.invalid/image.jpg")
	p := f.product(img)
	f.item(w, p, 1)

	if err := f.deleteItem(w, p); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if f.exists("product", p) || f.exists("image", img) {
		t.Errorf("product and remote_link image must be deleted")
	}
}
