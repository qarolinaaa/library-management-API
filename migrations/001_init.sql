CREATE TABLE IF NOT EXISTS books (
 id BIGSERIAL PRIMARY KEY, title TEXT NOT NULL, author TEXT NOT NULL,
 year INT NOT NULL CHECK (year BETWEEN 0 AND 2200), genre TEXT NOT NULL,
 total_copies INT NOT NULL CHECK (total_copies >= 0),
 available_copies INT NOT NULL CHECK (available_copies >= 0 AND available_copies <= total_copies)
);
CREATE TABLE IF NOT EXISTS readers (
 id BIGSERIAL PRIMARY KEY, first_name TEXT NOT NULL, last_name TEXT NOT NULL,
 email TEXT NOT NULL UNIQUE, age INT NOT NULL CHECK (age >= 0), is_active BOOLEAN NOT NULL DEFAULT TRUE
);
CREATE TABLE IF NOT EXISTS loans (
 id BIGSERIAL PRIMARY KEY, book_id BIGINT NOT NULL REFERENCES books(id),
 reader_id BIGINT NOT NULL REFERENCES readers(id), borrowed_at TIMESTAMPTZ NOT NULL,
 due_date TIMESTAMPTZ NOT NULL, returned_at TIMESTAMPTZ,
 is_returned BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS idx_loans_reader_active ON loans(reader_id) WHERE is_returned = FALSE;
CREATE INDEX IF NOT EXISTS idx_loans_book ON loans(book_id);
CREATE TABLE IF NOT EXISTS users (
 id BIGSERIAL PRIMARY KEY, username TEXT NOT NULL UNIQUE, email TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL, role TEXT NOT NULL DEFAULT 'USER' CHECK (role IN ('USER','ADMIN')),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
