package repository

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"bansos-backend/app/model"
)

var (
	ErrCertificateNotFound = errors.New("sertifikat tidak ditemukan")
	ErrCertificateExists   = errors.New("sertifikat sudah diterbitkan")
)

type CertificateRepository interface {
	Create(ctx context.Context, db DBTX, cert model.Certificate) (*model.Certificate, error)
	FindByIDForUpdate(ctx context.Context, db DBTX, id int) (*model.Certificate, error)
	FindBySerial(ctx context.Context, db DBTX, serial string) (*model.Certificate, error)
	FindByUserID(ctx context.Context, db DBTX, userID int) ([]model.Certificate, error)
	UpdateStatus(ctx context.Context, db DBTX, id int, status string) (*model.Certificate, error)
}

type certificateRepository struct{}

func NewCertificateRepository() CertificateRepository {
	return &certificateRepository{}
}

const certColumns = `id, serial, user_id, module_id, claim_id, status, issued_at, revoked_at, created_at`

func scanCert(row pgx.Row) (*model.Certificate, error) {
	var c model.Certificate
	err := row.Scan(&c.ID, &c.Serial, &c.UserID, &c.ModuleID, &c.ClaimID, &c.Status, &c.IssuedAt, &c.RevokedAt, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrCertificateNotFound
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (r *certificateRepository) Create(ctx context.Context, db DBTX, cert model.Certificate) (*model.Certificate, error) {
	row := db.QueryRow(ctx, `
		INSERT INTO certificates (serial, user_id, module_id, claim_id, status, issued_at)
		VALUES ($1, $2, $3, $4, 'issued', now())
		RETURNING `+certColumns,
		cert.Serial, cert.UserID, cert.ModuleID, cert.ClaimID)
	
	c, err := scanCert(row)
	if IsUniqueViolation(err) {
		return nil, ErrCertificateExists
	}
	return c, err
}

func (r *certificateRepository) FindByIDForUpdate(ctx context.Context, db DBTX, id int) (*model.Certificate, error) {
	row := db.QueryRow(ctx, `SELECT `+certColumns+` FROM certificates WHERE id = $1 FOR UPDATE`, id)
	return scanCert(row)
}

func (r *certificateRepository) FindBySerial(ctx context.Context, db DBTX, serial string) (*model.Certificate, error) {
	row := db.QueryRow(ctx, `SELECT `+certColumns+` FROM certificates WHERE serial = $1`, serial)
	return scanCert(row)
}

func (r *certificateRepository) FindByUserID(ctx context.Context, db DBTX, userID int) ([]model.Certificate, error) {
	rows, err := db.Query(ctx, `SELECT `+certColumns+` FROM certificates WHERE user_id = $1 ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, fmt.Errorf("query sertifikat: %w", err)
	}
	defer rows.Close()

	result := []model.Certificate{}
	for rows.Next() {
		c, err := scanCert(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, *c)
	}
	return result, rows.Err()
}

func (r *certificateRepository) UpdateStatus(ctx context.Context, db DBTX, id int, status string) (*model.Certificate, error) {
	row := db.QueryRow(ctx, `
		UPDATE certificates
		SET status = $2::varchar, revoked_at = CASE WHEN $2::varchar = 'revoked' THEN now() ELSE revoked_at END
		WHERE id = $1
		RETURNING `+certColumns, id, status)
	return scanCert(row)
}