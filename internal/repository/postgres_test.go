package repository

import (
	"context"
	"database/sql"
	_ "github.com/jackc/pgx/v5/stdlib"
	"os"
	"testing"
)

func integrationDB(t *testing.T) *sql.DB {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not configured")
	}
	db, e := sql.Open("pgx", dsn)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Ping(); e != nil {
		t.Fatal(e)
	}
	return db
}
func TestPostgresHealth(t *testing.T) {
	db := integrationDB(t)
	defer db.Close()
	if e := (&Store{DB: db}).Health(context.Background()); e != nil {
		t.Fatal(e)
	}
}
func TestPostgresBooksQuery(t *testing.T) {
	db := integrationDB(t)
	defer db.Close()
	if _, e := (&Store{DB: db}).Books(context.Background(), map[string]string{}); e != nil {
		t.Fatal(e)
	}
}
func TestBorrowRollbackOnMissingReader(t *testing.T) {
	db := integrationDB(t)
	defer db.Close()
	ctx := context.Background()
	var bookID int64
	e := db.QueryRowContext(ctx, `INSERT INTO books(title,author,year,genre,total_copies,available_copies) VALUES('Rollback test','Test',2024,'Test',1,1) RETURNING id`).Scan(&bookID)
	if e != nil {
		t.Fatal(e)
	}
	defer db.ExecContext(ctx, `DELETE FROM books WHERE id=$1`, bookID)
	_, e = (&Store{DB: db}).Borrow(ctx, bookID, 9223372036854770000)
	if e == nil {
		t.Fatal("expected missing reader error")
	}
	var available int
	if e = db.QueryRowContext(ctx, `SELECT available_copies FROM books WHERE id=$1`, bookID).Scan(&available); e != nil {
		t.Fatal(e)
	}
	if available != 1 {
		t.Fatalf("rollback failed: available=%d", available)
	}
}
