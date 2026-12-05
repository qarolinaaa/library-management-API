package repository

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")
var ErrUnavailable = errors.New("book not available")
var ErrLimit = errors.New("active loan limit reached")
var ErrForbidden = errors.New("reader inactive")

type Book struct {
	ID              int64  `json:"id"`
	Title           string `json:"title"`
	Author          string `json:"author"`
	Year            int    `json:"year"`
	Genre           string `json:"genre"`
	TotalCopies     int    `json:"totalCopies"`
	AvailableCopies int    `json:"availableCopies"`
}
type Reader struct {
	ID        int64  `json:"id"`
	FirstName string `json:"firstName"`
	LastName  string `json:"lastName"`
	Email     string `json:"email"`
	Age       int    `json:"age"`
	IsActive  bool   `json:"isActive"`
}
type Loan struct {
	ID         int64      `json:"id"`
	BookID     int64      `json:"bookId"`
	ReaderID   int64      `json:"readerId"`
	BorrowedAt time.Time  `json:"borrowedAt"`
	DueDate    time.Time  `json:"dueDate"`
	ReturnedAt *time.Time `json:"returnedAt"`
	IsReturned bool       `json:"isReturned"`
}
type User struct {
	ID        int64     `json:"id"`
	Username  string    `json:"username"`
	Email     string    `json:"email"`
	Role      string    `json:"role"`
	CreatedAt time.Time `json:"createdAt"`
}
type Store struct{ DB *sql.DB }

func (s *Store) Health(ctx context.Context) error { return s.DB.PingContext(ctx) }
func (s *Store) CreateUser(ctx context.Context, username, email, hash string) (User, error) {
	var u User
	e := s.DB.QueryRowContext(ctx, `INSERT INTO users(username,email,password_hash) VALUES($1,$2,$3) RETURNING id,username,email,role,created_at`, username, email, hash).Scan(&u.ID, &u.Username, &u.Email, &u.Role, &u.CreatedAt)
	if e != nil && strings.Contains(strings.ToLower(e.Error()), "unique") {
		return u, ErrConflict
	}
	return u, e
}
func (s *Store) UserByEmail(ctx context.Context, email string) (User, string, error) {
	var u User
	var hash string
	e := s.DB.QueryRowContext(ctx, `SELECT id,username,email,role,created_at,password_hash FROM users WHERE email=$1`, email).Scan(&u.ID, &u.Username, &u.Email, &u.Role, &u.CreatedAt, &hash)
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	return u, hash, e
}
func (s *Store) UserByID(ctx context.Context, id int64) (User, error) {
	var u User
	e := s.DB.QueryRowContext(ctx, `SELECT id,username,email,role,created_at FROM users WHERE id=$1`, id).Scan(&u.ID, &u.Username, &u.Email, &u.Role, &u.CreatedAt)
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	return u, e
}
func (s *Store) Books(ctx context.Context, filters map[string]string) ([]Book, error) {
	q := `SELECT id,title,author,year,genre,total_copies,available_copies FROM books WHERE 1=1`
	args := []any{}
	for _, k := range []string{"title", "author", "genre", "year"} {
		if v := filters[k]; v != "" {
			args = append(args, v)
			if k == "year" {
				q += fmt.Sprintf(" AND year=$%d", len(args))
			} else {
				q += fmt.Sprintf(" AND LOWER(%s) LIKE LOWER($%d)", k, len(args))
				args[len(args)-1] = "%" + v + "%"
			}
		}
	}
	q += " ORDER BY id"
	rows, e := s.DB.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Book{}
	for rows.Next() {
		var b Book
		if e = rows.Scan(&b.ID, &b.Title, &b.Author, &b.Year, &b.Genre, &b.TotalCopies, &b.AvailableCopies); e != nil {
			return nil, e
		}
		out = append(out, b)
	}
	return out, rows.Err()
}
func (s *Store) Book(ctx context.Context, id int64) (Book, error) {
	var b Book
	e := s.DB.QueryRowContext(ctx, `SELECT id,title,author,year,genre,total_copies,available_copies FROM books WHERE id=$1`, id).Scan(&b.ID, &b.Title, &b.Author, &b.Year, &b.Genre, &b.TotalCopies, &b.AvailableCopies)
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	return b, e
}
func (s *Store) CreateBook(ctx context.Context, b *Book) error {
	return s.DB.QueryRowContext(ctx, `INSERT INTO books(title,author,year,genre,total_copies,available_copies) VALUES($1,$2,$3,$4,$5,$6) RETURNING id`, b.Title, b.Author, b.Year, b.Genre, b.TotalCopies, b.AvailableCopies).Scan(&b.ID)
}
func (s *Store) UpdateBook(ctx context.Context, id int64, b Book) error {
	r, e := s.DB.ExecContext(ctx, `UPDATE books SET title=$1,author=$2,year=$3,genre=$4,total_copies=$5,available_copies=$6 WHERE id=$7 AND available_copies <= $5`, b.Title, b.Author, b.Year, b.Genre, b.TotalCopies, b.AvailableCopies, id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Store) DeleteBook(ctx context.Context, id int64) error {
	r, e := s.DB.ExecContext(ctx, `DELETE FROM books WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM loans WHERE book_id=$1 AND is_returned=FALSE)`, id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return ErrConflict
	}
	return nil
}
func (s *Store) Readers(ctx context.Context, name string) ([]Reader, error) {
	q := `SELECT id,first_name,last_name,email,age,is_active FROM readers`
	args := []any{}
	if name != "" {
		q += ` WHERE LOWER(first_name||' '||last_name) LIKE LOWER($1)`
		args = append(args, "%"+name+"%")
	}
	q += ` ORDER BY id`
	rows, e := s.DB.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Reader{}
	for rows.Next() {
		var x Reader
		if e = rows.Scan(&x.ID, &x.FirstName, &x.LastName, &x.Email, &x.Age, &x.IsActive); e != nil {
			return nil, e
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
func (s *Store) Reader(ctx context.Context, id int64) (Reader, error) {
	var x Reader
	e := s.DB.QueryRowContext(ctx, `SELECT id,first_name,last_name,email,age,is_active FROM readers WHERE id=$1`, id).Scan(&x.ID, &x.FirstName, &x.LastName, &x.Email, &x.Age, &x.IsActive)
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	return x, e
}
func (s *Store) CreateReader(ctx context.Context, x *Reader) error {
	e := s.DB.QueryRowContext(ctx, `INSERT INTO readers(first_name,last_name,email,age,is_active) VALUES($1,$2,$3,$4,$5) RETURNING id`, x.FirstName, x.LastName, x.Email, x.Age, x.IsActive).Scan(&x.ID)
	if e != nil && strings.Contains(strings.ToLower(e.Error()), "unique") {
		return ErrConflict
	}
	return e
}
func (s *Store) UpdateReader(ctx context.Context, id int64, x Reader) error {
	r, e := s.DB.ExecContext(ctx, `UPDATE readers SET first_name=$1,last_name=$2,email=$3,age=$4,is_active=$5 WHERE id=$6`, x.FirstName, x.LastName, x.Email, x.Age, x.IsActive, id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return ErrNotFound
	}
	return nil
}
func (s *Store) DeleteReader(ctx context.Context, id int64) error {
	r, e := s.DB.ExecContext(ctx, `DELETE FROM readers WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM loans WHERE reader_id=$1 AND is_returned=FALSE)`, id)
	if e != nil {
		return e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		return ErrConflict
	}
	return nil
}
func (s *Store) Loans(ctx context.Context, active bool, readerID int64) ([]Loan, error) {
	q := `SELECT id,book_id,reader_id,borrowed_at,due_date,returned_at,is_returned FROM loans WHERE 1=1`
	args := []any{}
	if active {
		q += ` AND is_returned=FALSE`
	}
	if readerID > 0 {
		args = append(args, readerID)
		q += fmt.Sprintf(` AND reader_id=$%d`, len(args))
	}
	q += ` ORDER BY id DESC`
	rows, e := s.DB.QueryContext(ctx, q, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Loan{}
	for rows.Next() {
		var l Loan
		if e = rows.Scan(&l.ID, &l.BookID, &l.ReaderID, &l.BorrowedAt, &l.DueDate, &l.ReturnedAt, &l.IsReturned); e != nil {
			return nil, e
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
func (s *Store) Loan(ctx context.Context, id int64) (Loan, error) {
	var l Loan
	e := s.DB.QueryRowContext(ctx, `SELECT id,book_id,reader_id,borrowed_at,due_date,returned_at,is_returned FROM loans WHERE id=$1`, id).Scan(&l.ID, &l.BookID, &l.ReaderID, &l.BorrowedAt, &l.DueDate, &l.ReturnedAt, &l.IsReturned)
	if errors.Is(e, sql.ErrNoRows) {
		e = ErrNotFound
	}
	return l, e
}
func (s *Store) Borrow(ctx context.Context, bookID, readerID int64) (Loan, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Loan{}, e
	}
	defer tx.Rollback()
	var active bool
	e = tx.QueryRowContext(ctx, `SELECT is_active FROM readers WHERE id=$1 FOR UPDATE`, readerID).Scan(&active)
	if errors.Is(e, sql.ErrNoRows) {
		return Loan{}, ErrNotFound
	}
	if e != nil {
		return Loan{}, e
	}
	if !active {
		return Loan{}, ErrForbidden
	}
	var count int
	e = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM loans WHERE reader_id=$1 AND is_returned=FALSE`, readerID).Scan(&count)
	if e != nil {
		return Loan{}, e
	}
	if count >= 5 {
		return Loan{}, ErrLimit
	}
	r, e := tx.ExecContext(ctx, `UPDATE books SET available_copies=available_copies-1 WHERE id=$1 AND available_copies>0`, bookID)
	if e != nil {
		return Loan{}, e
	}
	n, _ := r.RowsAffected()
	if n == 0 {
		var exists bool
		_ = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM books WHERE id=$1)`, bookID).Scan(&exists)
		if !exists {
			return Loan{}, ErrNotFound
		}
		return Loan{}, ErrUnavailable
	}
	now := time.Now().UTC()
	var l Loan
	e = tx.QueryRowContext(ctx, `INSERT INTO loans(book_id,reader_id,borrowed_at,due_date) VALUES($1,$2,$3,$4) RETURNING id,book_id,reader_id,borrowed_at,due_date,is_returned`, bookID, readerID, now, now.AddDate(0, 0, 14)).Scan(&l.ID, &l.BookID, &l.ReaderID, &l.BorrowedAt, &l.DueDate, &l.IsReturned)
	if e != nil {
		return Loan{}, e
	}
	if e = tx.Commit(); e != nil {
		return Loan{}, e
	}
	return l, nil
}
func (s *Store) Return(ctx context.Context, id int64) (Loan, error) {
	tx, e := s.DB.BeginTx(ctx, nil)
	if e != nil {
		return Loan{}, e
	}
	defer tx.Rollback()
	var l Loan
	e = tx.QueryRowContext(ctx, `SELECT id,book_id,reader_id,borrowed_at,due_date,returned_at,is_returned FROM loans WHERE id=$1 FOR UPDATE`, id).Scan(&l.ID, &l.BookID, &l.ReaderID, &l.BorrowedAt, &l.DueDate, &l.ReturnedAt, &l.IsReturned)
	if errors.Is(e, sql.ErrNoRows) {
		return l, ErrNotFound
	}
	if e != nil {
		return l, e
	}
	if l.IsReturned {
		return l, ErrConflict
	}
	now := time.Now().UTC()
	if _, e = tx.ExecContext(ctx, `UPDATE loans SET is_returned=TRUE,returned_at=$1 WHERE id=$2`, now, id); e != nil {
		return l, e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE books SET available_copies=LEAST(total_copies,available_copies+1) WHERE id=$1`, l.BookID); e != nil {
		return l, e
	}
	l.IsReturned = true
	l.ReturnedAt = &now
	if e = tx.Commit(); e != nil {
		return l, e
	}
	return l, nil
}

type Stats struct {
	TotalBooks      int       `json:"totalBooks"`
	TotalCopies     int       `json:"totalCopies"`
	AvailableCopies int       `json:"availableCopies"`
	Readers         int       `json:"readers"`
	ActiveLoans     int       `json:"activeLoans"`
	OverdueLoans    int       `json:"overdueLoans"`
	TopBooks        []TopBook `json:"topBooks"`
	MonthlyLoans    [12]int   `json:"monthlyLoans"`
}
type TopBook struct {
	BookID    int64  `json:"bookId"`
	Title     string `json:"title"`
	LoanCount int    `json:"loanCount"`
}

func (s *Store) Statistics(ctx context.Context) (Stats, error) {
	var z Stats
	e := s.DB.QueryRowContext(ctx, `SELECT COUNT(*),COALESCE(SUM(total_copies),0),COALESCE(SUM(available_copies),0) FROM books`).Scan(&z.TotalBooks, &z.TotalCopies, &z.AvailableCopies)
	if e != nil {
		return z, e
	}
	e = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FROM readers`).Scan(&z.Readers)
	if e != nil {
		return z, e
	}
	e = s.DB.QueryRowContext(ctx, `SELECT COUNT(*) FILTER(WHERE is_returned=FALSE),COUNT(*) FILTER(WHERE is_returned=FALSE AND due_date<NOW()) FROM loans`).Scan(&z.ActiveLoans, &z.OverdueLoans)
	if e != nil {
		return z, e
	}
	rows, e := s.DB.QueryContext(ctx, `SELECT b.id,b.title,COUNT(l.id) c FROM books b LEFT JOIN loans l ON l.book_id=b.id GROUP BY b.id,b.title ORDER BY c DESC,b.id LIMIT 3`)
	if e != nil {
		return z, e
	}
	defer rows.Close()
	z.TopBooks = []TopBook{}
	for rows.Next() {
		var t TopBook
		if e = rows.Scan(&t.BookID, &t.Title, &t.LoanCount); e != nil {
			return z, e
		}
		z.TopBooks = append(z.TopBooks, t)
	}
	rows2, e := s.DB.QueryContext(ctx, `SELECT EXTRACT(MONTH FROM borrowed_at)::int,COUNT(*) FROM loans WHERE EXTRACT(YEAR FROM borrowed_at)=EXTRACT(YEAR FROM NOW()) GROUP BY 1`)
	if e != nil {
		return z, e
	}
	defer rows2.Close()
	for rows2.Next() {
		var m, c int
		if e = rows2.Scan(&m, &c); e != nil {
			return z, e
		}
		if m >= 1 && m <= 12 {
			z.MonthlyLoans[m-1] = c
		}
	}
	return z, rows2.Err()
}
