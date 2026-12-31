package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrResetTokenInvalid   = errors.New("tautan reset tidak berlaku")
	ErrGoogleLinkForbidden = errors.New("akun dengan email ini harus masuk memakai password")
)

const ResetTokenTTL = 30 * time.Minute

// SessionValid memeriksa apakah sesi dibuat setelah reset password terakhir.
func SessionValid(ctx context.Context, db *pgxpool.Pool, userID int64, issuedAt time.Time) (bool, error) {
	var ok bool
	// sessions_valid_from diisi dari jam app, sama seperti JWT, karena jam container bisa berbeda.
	// JWT hanya menyimpan detik, jadi batasnya juga dibulatkan ke detik.
	err := db.QueryRow(ctx, `
        SELECT date_trunc('second', sessions_valid_from) <= $2 FROM users WHERE id = $1
    `, userID, issuedAt).Scan(&ok)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return ok, err
}

// CreateResetToken mengembalikan "" bila email tidak terdaftar atau tautan baru saja dikirim.
func CreateResetToken(ctx context.Context, db *pgxpool.Pool, email string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	hash := sha256.Sum256([]byte(token))
	tag, err := db.Exec(ctx, `
        INSERT INTO password_resets (token_hash, user_id, expires_at)
        SELECT $1, u.id, NOW() + $3::interval FROM users u
        WHERE u.email = $2 AND NOT EXISTS (
            SELECT 1 FROM password_resets r WHERE r.user_id = u.id AND r.created_at > NOW() - INTERVAL '1 minute'
        )
    `, hash[:], email, ResetTokenTTL)
	if err != nil {
		return "", fmt.Errorf("gagal membuat token reset: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return "", nil
	}
	return token, nil
}

// ResetPassword memakai token satu kali, mengganti password, dan mengeluarkan semua sesi lama.
func ResetPassword(ctx context.Context, db *pgxpool.Pool, token, passwordHash string) (string, error) {
	hash := sha256.Sum256([]byte(token))
	var email string
	err := pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var userID int64
		err := tx.QueryRow(ctx, `
            DELETE FROM password_resets WHERE token_hash = $1 AND expires_at > NOW() RETURNING user_id
        `, hash[:]).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrResetTokenInvalid
		}
		if err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `
            UPDATE users SET password_hash = $2, sessions_valid_from = $3 WHERE id = $1 RETURNING email
        `, userID, passwordHash, time.Now()).Scan(&email); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM password_resets WHERE user_id = $1 OR expires_at <= NOW()`, userID)
		return err
	})
	return email, err
}

type GoogleIdentity struct {
	Sub   string
	Email string
	Name  string
	// Authoritative: Google sendiri yang mengelola alamat email ini (Gmail atau Workspace).
	Authoritative bool
}

// FindOrCreateGoogleUser juga melaporkan apakah password lama dimatikan karena akun baru disambungkan.
func FindOrCreateGoogleUser(ctx context.Context, db *pgxpool.Pool, g GoogleIdentity) (userID int64, passwordCleared bool, err error) {
	err = pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE google_sub = $1`, g.Sub).Scan(&userID)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		err = tx.QueryRow(ctx, `
            INSERT INTO users (email, password_hash, google_sub, name) VALUES ($1, '', $2, $3)
            ON CONFLICT (email) DO NOTHING RETURNING id
        `, g.Email, g.Sub, g.Name).Scan(&userID)
		if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if !g.Authoritative {
			return ErrGoogleLinkForbidden
		}
		// Pendaftaran biasa tidak membuktikan kepemilikan email. Password dan sesi lama dimatikan
		// supaya orang yang lebih dulu mendaftarkan email ini tidak ikut memegang akunnya.
		err = tx.QueryRow(ctx, `
            UPDATE users SET google_sub = $2, password_hash = '', sessions_valid_from = $3
            WHERE email = $1 AND google_sub IS NULL RETURNING id
        `, g.Email, g.Sub, time.Now()).Scan(&userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrGoogleLinkForbidden
		}
		passwordCleared = err == nil
		return err
	})
	return userID, passwordCleared, err
}
