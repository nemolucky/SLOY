package migrations_test

import (
	"database/sql"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3"
)

func checkCatalogSchema(t *testing.T, db *sql.DB) {
	t.Helper()
	var correct bool
	if err := db.QueryRow(`SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_schema='catalog' AND table_name='categories' AND column_name='is_active'
		  AND data_type='boolean' AND is_nullable='NO' AND column_default='true'
	)`).Scan(&correct); err != nil || !correct {
		t.Fatalf("categories.is_active column contract: %v, %v", correct, err)
	}

	tx, err := db.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := tx.QueryRow(`INSERT INTO catalog.categories(title) VALUES ('Default activity') RETURNING is_active`).Scan(&correct); err != nil || !correct {
		t.Fatalf("category default activity: %v, %v", correct, err)
	}
	if _, err := tx.Exec(`INSERT INTO catalog.products(title,price,unit) VALUES ('Minimum price',1,'piece')`); err != nil {
		t.Fatal(err)
	}
	for _, price := range []int{0, -1} {
		if _, err := tx.Exec("SAVEPOINT price_check"); err != nil {
			t.Fatal(err)
		}
		_, err := tx.Exec(`INSERT INTO catalog.products(title,price,unit) VALUES ('Invalid price',$1,'piece')`, price)
		requirePriceConstraint(t, err)
		if _, err := tx.Exec("ROLLBACK TO SAVEPOINT price_check"); err != nil {
			t.Fatal(err)
		}
	}
}

func requirePriceConstraint(t *testing.T, err error) {
	t.Helper()
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" || pgErr.ConstraintName != "products_price_ck" {
		t.Fatalf("expected products_price_ck violation, got %v", err)
	}
}

func testCatalogUpgrade(t *testing.T, db *sql.DB) {
	const previous = 20261229180000 // Last migration on main at the Catalog baseline.
	const current = 20261230102037
	run := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	version := func(want int64) {
		t.Helper()
		got, err := goose.GetDBVersion(db)
		run(err)
		if got != want {
			t.Fatalf("migration version = %d, want %d", got, want)
		}
	}
	activityColumn := func(want bool) {
		t.Helper()
		var found bool
		run(db.QueryRow(`SELECT EXISTS (
			SELECT 1 FROM information_schema.columns
			WHERE table_schema='catalog' AND table_name='categories' AND column_name='is_active'
		)`).Scan(&found))
		if found != want {
			t.Fatalf("activity column exists = %v, want %v", found, want)
		}
	}

	run(goose.DownTo(db, "..", previous))
	version(previous)
	activityColumn(false)
	_, err := db.Exec(`
		INSERT INTO auth.accounts(id,email) VALUES ('00000000-0000-4000-8000-000000000091','catalog-upgrade@example.test');
		INSERT INTO media.images(id,uploaded_by,object_key,content_type,size_bytes,visibility,status,upload_completed)
		VALUES ('00000000-0000-4000-8000-000000000092','00000000-0000-4000-8000-000000000091','catalog-legacy','image/png',50,'public','ready',true);
		INSERT INTO catalog.categories(id,title,created_at,updated_at)
		VALUES ('00000000-0000-4000-8000-000000000093','Legacy category','2025-01-01T10:00:00Z','2025-01-02T10:00:00Z');
		INSERT INTO catalog.products(id,title,price,unit,description,weight_grams,created_at,updated_at)
		VALUES ('00000000-0000-4000-8000-000000000094','Legacy cake',1,'set','Old description',700,'2025-02-01T10:00:00Z','2025-02-02T10:00:00Z');
		INSERT INTO catalog.nutrition_facts(product_id,calories) VALUES ('00000000-0000-4000-8000-000000000094',320.50);
		INSERT INTO catalog.product_categories(product_id,category_id)
		VALUES ('00000000-0000-4000-8000-000000000094','00000000-0000-4000-8000-000000000093');
		INSERT INTO catalog.product_images(product_id,image_id,sort_order)
		VALUES ('00000000-0000-4000-8000-000000000094','00000000-0000-4000-8000-000000000092',0);
	`)
	run(err)
	data := catalogSnapshot(t, db)
	const setPrice = `UPDATE catalog.products SET price=$1 WHERE id='00000000-0000-4000-8000-000000000094'`
	_, err = db.Exec(setPrice, 0)
	run(err)
	zeroData := catalogSnapshot(t, db)
	requirePriceConstraint(t, goose.UpTo(db, "..", current))
	version(previous)
	activityColumn(false)
	if got := catalogSnapshot(t, db); got != zeroData {
		t.Fatal("failed upgrade changed data, constraints or indexes")
	}

	_, err = db.Exec(setPrice, 1)
	run(err)
	run(goose.UpTo(db, "..", current))
	version(current)
	checkCatalogSchema(t, db)
	var active bool
	run(db.QueryRow(`SELECT is_active FROM catalog.categories WHERE id='00000000-0000-4000-8000-000000000093'`).Scan(&active))
	if !active || catalogSnapshot(t, db) != data {
		t.Fatal("upgrade changed historical data, constraints or indexes")
	}

	_, err = db.Exec(`UPDATE catalog.categories SET is_active=false`)
	run(err)
	run(goose.DownTo(db, "..", previous))
	activityColumn(false)
	if catalogSnapshot(t, db) != data {
		t.Fatal("rollback changed unrelated catalog data, constraints or indexes")
	}
	_, err = db.Exec(setPrice, 0)
	run(err)
	_, err = db.Exec(setPrice, -1)
	requirePriceConstraint(t, err)
	_, err = db.Exec(setPrice, 1)
	run(err)
	run(goose.UpTo(db, "..", current))
	version(current)
	run(db.QueryRow(`SELECT is_active FROM catalog.categories WHERE id='00000000-0000-4000-8000-000000000093'`).Scan(&active))
	if !active || catalogSnapshot(t, db) != data {
		t.Fatal("reapply failed to restore default activity or changed unrelated data")
	}
}

// Exclude precisely the two schema changes while comparing historical data and DDL.
func catalogSnapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	var snapshot string
	err := db.QueryRow(`SELECT jsonb_build_array(
		(SELECT jsonb_agg(to_jsonb(p) ORDER BY id) FROM catalog.products p),
		(SELECT jsonb_agg(to_jsonb(c)-'is_active' ORDER BY id) FROM catalog.categories c),
		(SELECT jsonb_agg(to_jsonb(n) ORDER BY product_id) FROM catalog.nutrition_facts n),
		(SELECT jsonb_agg(to_jsonb(c) ORDER BY product_id,category_id) FROM catalog.product_categories c),
		(SELECT jsonb_agg(to_jsonb(i) ORDER BY product_id,image_id) FROM catalog.product_images i),
		(SELECT jsonb_agg(indexdef ORDER BY indexname) FROM pg_indexes WHERE schemaname='catalog'),
		(SELECT jsonb_agg(jsonb_build_array(conname,pg_get_constraintdef(oid)) ORDER BY conname)
		 FROM pg_constraint
		 WHERE connamespace='catalog'::regnamespace AND conname <> 'products_price_ck'
		   AND conname <> 'categories_is_active_not_null')
	)::text`).Scan(&snapshot)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot
}
