package migrations_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// This suite creates its own disposable server. It never accepts a database DSN.
// Run from backend: SLOY_MIGRATION_TEST=1 go test -v ./migrations/tests
func TestMigrations(t *testing.T) {
	if os.Getenv("SLOY_MIGRATION_TEST") != "1" {
		t.Skip("set SLOY_MIGRATION_TEST=1 to create disposable PostgreSQL 18")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	docker := func(args ...string) string {
		t.Helper()
		command := exec.CommandContext(ctx, "docker", args...)
		var stderr strings.Builder
		command.Stderr = &stderr
		out, err := command.Output()
		if err != nil {
			t.Fatalf("docker %v: %v: %s %s", args, err, out, stderr.String())
		}
		return strings.TrimSpace(string(out))
	}
	container := docker("run", "--detach", "--rm", "--label", "sloy.migration-test=true", "--publish", "127.0.0.1::5432", "--env", "POSTGRES_PASSWORD=sloy-test-only", "--env", "POSTGRES_USER=sloy_test", "--env", "POSTGRES_DB=sloy_test", "postgres:18-alpine")
	t.Cleanup(func() {
		out, err := exec.Command("docker", "rm", "--force", container).CombinedOutput()
		if err != nil {
			t.Errorf("remove test container: %v: %s", err, out)
		}
	})
	address := docker("port", container, "5432/tcp")
	db, err := sql.Open("pgx", "postgres://sloy_test:sloy-test-only@"+address+"/sloy_test?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for {
		if err = db.PingContext(ctx); err == nil {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal(err)
		case <-time.After(200 * time.Millisecond):
		}
	}
	var database, user, version string
	if err = db.QueryRow("SELECT current_database(), current_user, current_setting('server_version')").Scan(&database, &user, &version); err != nil {
		t.Fatal(err)
	}
	if database != "sloy_test" || user != "sloy_test" || !strings.HasPrefix(version, "18.") {
		t.Fatalf("unexpected target %s %s %s", database, user, version)
	}
	t.Logf("isolated target: %s database=%s user=%s PostgreSQL=%s", address, database, user, version)
	if err = goose.SetDialect("postgres"); err != nil {
		t.Fatal(err)
	}
	run := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec("CREATE TABLE public.migration_sentinel (payload text NOT NULL); INSERT INTO public.migration_sentinel VALUES ('preserve me')")
	run(err)
	run(goose.Up(db, ".."))
	run(goose.Up(db, ".."))
	run(goose.Status(db, ".."))
	t.Run("catalog fresh schema", func(t *testing.T) { checkCatalogSchema(t, db) })
	t.Run("catalog upgrade and rollback", func(t *testing.T) { testCatalogUpgrade(t, db) })
	var count int
	run(db.QueryRow("SELECT count(*) FROM information_schema.tables WHERE table_schema IN ('auth','users','media','catalog','orders','chat') AND table_type='BASE TABLE'").Scan(&count))
	if count != 14 {
		t.Fatalf("tables=%d", count)
	}
	var boundary int64
	// Discover the starter boundary: starter files may have been removed.
	run(db.QueryRow("SELECT COALESCE(max(version_id), 0) FROM goose_db_version WHERE is_applied AND version_id < 20261221201313").Scan(&boundary))
	old := []string{}
	for _, name := range []string{"auth", "users", "catalog", "basket", "orders", "chat", "notifications"} {
		var present bool
		run(db.QueryRow("SELECT to_regclass($1) IS NOT NULL", "public.mod_"+name).Scan(&present))
		if present {
			old = append(old, name)
		}
	}
	// Reset only the domain objects, seed available starter tables, then upgrade.
	run(goose.DownTo(db, "..", boundary))
	for _, name := range old {
		_, err = db.Exec("INSERT INTO public.mod_" + name + " (name) VALUES ('migration sentinel')")
		run(err)
	}
	run(goose.Up(db, ".."))
	run(goose.Up(db, ".."))
	t.Run("integrity", func(t *testing.T) { checkIntegrity(t, db) })
	t.Run("image cleanup migration backfills legacy deletions", func(t *testing.T) {
		run := func(err error) {
			t.Helper()
			if err != nil {
				t.Fatal(err)
			}
		}
		const legacyID = "00000000-0000-0000-0000-000000000099"
		const previous = 20261225130100
		run(goose.DownTo(db, "..", previous))
		_, err := db.Exec(`WITH uploader AS (
    INSERT INTO auth.accounts(email) VALUES ('legacy-image@example.test') RETURNING id
   )
   INSERT INTO media.images(id,uploaded_by,object_key,visibility,status)
   SELECT $1,id,'legacy-deleted','private','deleted' FROM uploader`, legacyID)
		run(err)
		run(goose.Up(db, ".."))
		var backfilled bool
		run(db.QueryRow(`SELECT deleted_at=updated_at AND object_deleted_at IS NULL AND NOT upload_completed
    FROM media.images WHERE id=$1`, legacyID).Scan(&backfilled))
		if !backfilled {
			t.Fatal("legacy deletion was not conservatively backfilled")
		}
		for _, query := range []string{
			"UPDATE media.images SET deleted_at=NULL WHERE id=$1",
			"UPDATE media.images SET object_deleted_at=deleted_at WHERE id=$1",
			"UPDATE media.images SET upload_completed=true, object_deleted_at=deleted_at-interval '1 second' WHERE id=$1",
			"UPDATE media.images SET status='pending' WHERE id=$1",
		} {
			if _, err := db.Exec(query, legacyID); err == nil {
				t.Fatalf("cleanup invariant accepted %s", query)
			}
		}
	})

	files, err := filepath.Glob("../*_sloy_*.sql")
	run(err)
	for range files {
		run(goose.Down(db, ".."))
	}
	v, err := goose.GetDBVersion(db)
	run(err)
	if v != boundary {
		t.Fatalf("rollback version=%d", v)
	}
	run(db.QueryRow("SELECT count(*) FROM information_schema.schemata WHERE schema_name IN ('auth','users','media','catalog','orders','chat')").Scan(&count))
	if count != 0 {
		t.Fatalf("new schemas remaining after rollback: %d", count)
	}
	run(db.QueryRow("SELECT count(*) FROM public.migration_sentinel WHERE payload='preserve me'").Scan(&count))
	if count != 1 {
		t.Fatal("unrelated data lost during rollback")
	}
	for _, name := range old {
		run(db.QueryRow("SELECT count(*) FROM public.mod_" + name + " WHERE name='migration sentinel'").Scan(&count))
		if count != 1 {
			t.Fatalf("lost mod_%s sentinel", name)
		}
	}
	run(goose.Up(db, ".."))
	run(goose.Up(db, ".."))
	t.Run("integrity_after_reapply", func(t *testing.T) { checkIntegrity(t, db) })
	for _, name := range old {
		run(db.QueryRow("SELECT count(*) FROM public.mod_" + name + " WHERE name='migration sentinel'").Scan(&count))
		if count != 1 {
			t.Fatalf("lost mod_%s sentinel", name)
		}
	}
}

func checkIntegrity(t *testing.T, db *sql.DB) {
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	good := func(q string) {
		t.Helper()
		if _, err := tx.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	bad := func(label, q, state string) {
		t.Helper()
		good("SAVEPOINT invalid_row")
		_, err := tx.Exec(q)
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != state {
			t.Errorf("%s: expected %s, got %v", label, state, err)
		}
		good("ROLLBACK TO SAVEPOINT invalid_row")
		good("RELEASE SAVEPOINT invalid_row")
	}
	var generatedVersion int
	if err := tx.QueryRow("INSERT INTO auth.accounts(email) VALUES ('uuid-version@example.test') RETURNING uuid_extract_version(id)").Scan(&generatedVersion); err != nil {
		t.Fatal(err)
	}
	if generatedVersion != 7 {
		t.Fatalf("generated UUID version=%d", generatedVersion)
	}
	var defaults int
	if err := tx.QueryRow(`SELECT count(*) FROM pg_attrdef d JOIN pg_class c ON c.oid=d.adrelid JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname IN ('auth','users','media','catalog','orders','chat') AND pg_get_expr(d.adbin,d.adrelid)='uuidv7()'`).Scan(&defaults); err != nil {
		t.Fatal(err)
	}
	if defaults != 9 {
		t.Fatalf("UUIDv7 defaults=%d, want 9", defaults)
	}
	good(`INSERT INTO auth.accounts(id,email) VALUES ('00000000-0000-0000-0000-000000000001','customer@example.test'),('00000000-0000-0000-0000-000000000002','admin@example.test')`)
	good(`INSERT INTO users.users(id,first_name,last_name) VALUES ('00000000-0000-0000-0000-000000000001','First','Last')`)
	good(`INSERT INTO catalog.products(id,title,price,unit,weight_grams) VALUES ('00000000-0000-0000-0000-000000000003','Cake',100,'piece',500)`)
	good(`INSERT INTO catalog.nutrition_facts(product_id,protein) VALUES ('00000000-0000-0000-0000-000000000003',0)`)
	good(`INSERT INTO media.images(id,uploaded_by,object_key,visibility,status,content_type,size_bytes) VALUES ('00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000001','reference','private','ready','image/png',1)`)
	good(`INSERT INTO orders.orders(id,user_id,order_number,type,recipient_name,recipient_phone,description,approximate_budget,idempotency_key,request_hash) VALUES ('00000000-0000-0000-0000-000000000005','00000000-0000-0000-0000-000000000001','custom-1','custom','Name','123','Cake please','5 000 – 7 000 ₽','00000000-0000-0000-0000-000000000006','hash')`)
	good(`INSERT INTO orders.orders(id,user_id,order_number,type,recipient_name,recipient_phone,fulfillment_type,subtotal_price,total_price,basket_revision,idempotency_key,request_hash) VALUES ('00000000-0000-0000-0000-000000000007','00000000-0000-0000-0000-000000000001','catalog-1','catalog','Name','123','pickup',100,100,'00000000-0000-0000-0000-000000000008','00000000-0000-0000-0000-000000000009','hash')`)
	good(`INSERT INTO orders.order_items(order_id,product_id,product_title,unit_price,quantity,unit) VALUES ('00000000-0000-0000-0000-000000000007','00000000-0000-0000-0000-000000000003','Cake',100,1,'piece')`)
	good(`INSERT INTO orders.order_status_history(order_id,new_status,version) VALUES ('00000000-0000-0000-0000-000000000005','pending',1)`)
	good(`INSERT INTO chat.chats(id,order_id) VALUES ('00000000-0000-0000-0000-000000000010','00000000-0000-0000-0000-000000000005')`)
	good(`INSERT INTO chat.messages(id,chat_id,sender_id,kind,client_message_id) VALUES ('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000010','00000000-0000-0000-0000-000000000001','order_reference',uuidv7())`)
	good(`INSERT INTO chat.message_attachments(message_id,image_id) VALUES ('00000000-0000-0000-0000-000000000011','00000000-0000-0000-0000-000000000004')`)
	tests := []struct{ label, q, state string }{
		{"duplicate email", `INSERT INTO auth.accounts(email) VALUES ('customer@example.test')`, "23505"},
		{"canonical email", `INSERT INTO auth.accounts(email) VALUES ('UPPER@example.test')`, "23514"},
		{"nonpositive auth version", `INSERT INTO auth.accounts(email,auth_version) VALUES ('bad-auth-version@example.test',0)`, "23514"},
		{"missing email", `INSERT INTO auth.accounts(email) VALUES (NULL)`, "23514"},
		{"whitespace profile", `UPDATE users.users SET first_name=E' \t\n'`, "23514"},
		{"negative price", `UPDATE catalog.products SET price=-1`, "23514"},
		{"empty nutrition", `UPDATE catalog.nutrition_facts SET protein=NULL`, "23514"},
		{"NaN nutrition", `UPDATE catalog.nutrition_facts SET protein='NaN'`, "23514"},
		{"negative nutrition", `UPDATE catalog.nutrition_facts SET protein=-1`, "23514"},
		{"empty custom", `UPDATE orders.orders SET description=' ' WHERE type='custom'`, "23514"},
		{"custom budget whitespace", `UPDATE orders.orders SET approximate_budget=E'\t' WHERE type='custom'`, "23514"},
		{"zero quantity", `UPDATE orders.order_items SET quantity=0`, "23514"},
		{"invalid FK", `UPDATE orders.order_items SET product_id=uuidv7()`, "23503"},
		{"confirm without date", `UPDATE orders.orders SET status='confirmed' WHERE type='catalog'`, "23514"},
		{"confirm without address", `UPDATE orders.orders SET status='confirmed',fulfillment_at=now(),fulfillment_type='delivery' WHERE type='catalog'`, "23514"},
		{"custom missing terms", `UPDATE orders.orders SET status='confirmed' WHERE type='custom'`, "23514"},
		{"catalog missing total", `UPDATE orders.orders SET total_price=NULL WHERE type='catalog'`, "23514"},
		{"catalog wrong total", `UPDATE orders.orders SET total_price=101 WHERE type='catalog'`, "23514"},
		{"adjustment without reason", `UPDATE orders.orders SET total_price=101,adjustment_amount=1 WHERE type='catalog'`, "23514"},
		{"second chat", `INSERT INTO chat.chats(order_id) SELECT order_id FROM chat.chats`, "23505"},
		{"second reference", `INSERT INTO chat.messages(chat_id,sender_id,kind,client_message_id) SELECT chat_id,sender_id,kind,uuidv7() FROM chat.messages`, "23505"},
		{"message retry", `INSERT INTO chat.messages(chat_id,sender_id,client_message_id) SELECT chat_id,sender_id,client_message_id FROM chat.messages`, "23505"},
		{"duplicate history version", `INSERT INTO orders.order_status_history(order_id,new_status,version) SELECT order_id,new_status,version FROM orders.order_status_history`, "23505"},
		{"invalid initial history", `UPDATE orders.order_status_history SET previous_status='pending'`, "23514"},
		{"NULL history bypass", `UPDATE orders.order_status_history SET version=2`, "23514"},
		{"invalid transition", `UPDATE orders.order_status_history SET version=2,previous_status='completed',new_status='pending'`, "23514"},
		{"historical product deletion", `DELETE FROM catalog.products`, "23001"},
		{"anonymization before deletion", `UPDATE auth.accounts SET email=NULL,deleted_at=now(),anonymized_at=now()-interval '1 second'`, "23514"},
		{"ready file missing metadata", `UPDATE media.images SET size_bytes=NULL`, "23514"},
	}
	for _, tt := range tests {
		bad(tt.label, tt.q, tt.state)
	}
	// Clone complete rows while replacing only the primary and business number keys.
	for _, field := range []string{"idempotency_key", "basket_revision"} {
		other := "idempotency_key"
		if field == other {
			other = "basket_revision"
		}
		bad("duplicate "+field, fmt.Sprintf(`INSERT INTO orders.orders SELECT (jsonb_populate_record(NULL::orders.orders,to_jsonb(o)||jsonb_build_object('id',uuidv7(),'order_number','duplicate','%s',uuidv7()))).* FROM orders.orders o WHERE type='catalog'`, other), "23505")
	}
	good(`UPDATE orders.orders SET status='cancelled' WHERE type='custom'`)
	good(`INSERT INTO orders.order_status_history(order_id,previous_status,new_status,version) VALUES ('00000000-0000-0000-0000-000000000005','pending','cancelled',2)`)
	good(`UPDATE orders.orders SET status='confirmed',fulfillment_at=now() WHERE type='catalog'`)
	good(`UPDATE auth.accounts SET deleted_at=now() WHERE email='customer@example.test'`)
	bad("reserved email", `INSERT INTO auth.accounts(email) VALUES ('customer@example.test')`, "23505")
	good(`UPDATE auth.accounts SET email=NULL,deleted_at=now()-interval '168 hours',anonymized_at=now() WHERE email='customer@example.test'`)
	good(`INSERT INTO auth.accounts(email) VALUES ('customer@example.test')`)
}
