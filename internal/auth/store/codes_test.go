package store

import (
	"crypto/sha256"
	"database/sql"
	"errors"
	"testing"
	"time"

	"go.xchunk.org/vela/internal/auth/model"
)

func TestCodeLifecycle(t *testing.T) {
	ctx := t.Context()
	db, _ := openTestStore(t)
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	execSQL(t, db, `INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES('user','alice','fixture',0,0)`)
	session := "session"
	expiry := now.Add(time.Hour)
	putSession(t, db, session, "full", now, expiry)
	binding := sha256.Sum256([]byte("fixture browser"))
	for _, name := range []string{"issued", "concurrent", "expired"} {
		req := model.AuthRequest{ID: name, SessionID: &session, BindingHash: binding[:], CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(30 * time.Minute).UnixMilli()}
		if err := db.CreateAuthRequest(ctx, req); err != nil {
			t.Fatal(err)
		}
		code := sha256.Sum256([]byte(name))
		if err := db.SaveBoundCode(ctx, name, binding[:], code[:], clock, time.Hour); err != nil {
			t.Fatal(err)
		}
	}
	issued := sha256.Sum256([]byte("issued"))
	if id, err := db.ConsumeAuthCode(ctx, issued[:], clock, time.Hour); err != nil || id != "issued" {
		t.Fatalf("code use: %q, %v", id, err)
	}
	if got, err := db.IssueAuthAccessToken(ctx, "issued", "token", clock, time.Hour); err != nil || !got.Equal(expiry) {
		t.Fatalf("access token expiry: %v, %v", got, err)
	}
	if _, err := db.ConsumeAuthCode(ctx, issued[:], clock, time.Hour); !errors.Is(err, model.ErrExpiredRequest) {
		t.Fatalf("used code: %v", err)
	}
	if _, err := db.AccessTokenByID(ctx, "token"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("token must be revoked: %v", err)
	}

	concurrent := sha256.Sum256([]byte("concurrent"))
	results := make(chan error, 20)
	for range 20 {
		go func() { _, err := db.ConsumeAuthCode(ctx, concurrent[:], clock, time.Hour); results <- err }()
	}
	winners := 0
	for range 20 {
		if err := <-results; err == nil {
			winners++
		} else if !errors.Is(err, model.ErrExpiredRequest) {
			t.Fatal(err)
		}
	}
	if winners != 1 {
		t.Fatalf("expected one code use, got %d", winners)
	}
	if _, err := db.IssueAuthAccessToken(ctx, "concurrent", "late-token", clock, time.Hour); !errors.Is(err, model.ErrExpiredRequest) {
		t.Fatalf("grant with repeated code use accepted for issuance: %v", err)
	}

	now = now.Add(time.Minute)
	expired := sha256.Sum256([]byte("expired"))
	if _, err := db.ConsumeAuthCode(ctx, expired[:], clock, time.Hour); !errors.Is(err, model.ErrExpiredRequest) {
		t.Fatalf("code accepted at deadline: %v", err)
	}
}
