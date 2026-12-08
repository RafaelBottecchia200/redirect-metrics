package redirect

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrCollision = errors.New("short code allocation exhausted")

type Link struct {
	Code   string `json:"code"`
	Target string `json:"target"`
	Clicks int64  `json:"clicks"`
}

type Store struct{ DB *pgxpool.Pool }

func (s Store) Init(ctx context.Context) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT pg_advisory_xact_lock(181491)"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS links (
   code TEXT PRIMARY KEY, target TEXT NOT NULL, clicks BIGINT NOT NULL DEFAULT 0,
   created_at TIMESTAMPTZ NOT NULL DEFAULT now()
 )`)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s Store) Create(ctx context.Context, target string, generate func() (string, error)) (Link, error) {
	for attempt := 0; attempt < 8; attempt++ {
		code, err := generate()
		if err != nil {
			return Link{}, err
		}
		result, err := s.DB.Exec(ctx, "INSERT INTO links(code,target) VALUES($1,$2) ON CONFLICT DO NOTHING", code, target)
		if err != nil {
			return Link{}, err
		}
		if result.RowsAffected() == 1 {
			return Link{Code: code, Target: target}, nil
		}
	}
	return Link{}, ErrCollision
}

func (s Store) Lookup(ctx context.Context, code string) (Link, error) {
	link := Link{Code: code}
	err := s.DB.QueryRow(ctx, "SELECT target,clicks FROM links WHERE code=$1", code).Scan(&link.Target, &link.Clicks)
	return link, err
}

func (s Store) Recent(ctx context.Context) ([]Link, error) {
	rows, err := s.DB.Query(ctx, "SELECT code,target,clicks FROM links ORDER BY created_at DESC LIMIT 20")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	links := []Link{}
	for rows.Next() {
		var link Link
		if err := rows.Scan(&link.Code, &link.Target, &link.Clicks); err != nil {
			return nil, err
		}
		links = append(links, link)
	}
	return links, rows.Err()
}

func (s Store) Flush(ctx context.Context, counts map[string]int64) error {
	codes := make([]string, 0, len(counts))
	clicks := make([]int64, 0, len(counts))
	for code, count := range counts {
		codes = append(codes, code)
		clicks = append(clicks, count)
	}
	_, err := s.DB.Exec(ctx, `UPDATE links SET clicks=links.clicks + batch.count
  FROM unnest($1::text[], $2::bigint[]) AS batch(code,count) WHERE links.code=batch.code`, codes, clicks)
	return err
}

func Code() (string, error) {
	var bytes [7]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes[:]), nil
}

func ValidateTarget(input string) (string, error) {
	input = strings.TrimSpace(input)
	parsed, err := url.Parse(input)
	if err != nil || len(input) > 2048 || parsed.Hostname() == "" || parsed.User != nil ||
		(parsed.Scheme != "http" && parsed.Scheme != "https") || strings.Contains(input, "\\") {
		return "", errors.New("enter an absolute HTTP or HTTPS URL without credentials")
	}
	return parsed.String(), nil
}
