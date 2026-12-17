package postgres

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"github.com/grulex/go-wishlist/pkg/file"
	"github.com/grulex/go-wishlist/pkg/txctx"
	"github.com/jmoiron/sqlx"
	"image"
	"io"
	"time"
)

type filePersistent struct {
	ID        string    `db:"id"`
	Content   []byte    `db:"content"`
	CreatedAt time.Time `db:"created_at"`
}

type Storage struct {
	db *sqlx.DB
}

func NewPostgresStorage(db *sqlx.DB) *Storage {
	return &Storage{db: db}
}

type dbExecutor interface {
	GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
	NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
}

func (s *Storage) q(ctx context.Context) dbExecutor {
	if tx := txctx.FromContext(ctx); tx != nil {
		return tx
	}
	return s.db
}

func (s *Storage) GetFileReader(ctx context.Context, fileID file.ID) (io.ReadCloser, error) {
	query := `SELECT * FROM file WHERE id = $1`
	var buf filePersistent
	err := s.q(ctx).GetContext(ctx, &buf, query, string(fileID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, file.ErrNotFound
		}
		return nil, err
	}
	readCloser := io.NopCloser(bytes.NewReader(buf.Content))
	return readCloser, nil
}

func (s *Storage) UploadImageFile(ctx context.Context, reader io.Reader) ([]file.ImageSize, error) {
	query := `
		INSERT INTO file (
			id,
			content,
			created_at
		) VALUES (
			:id,
			:content,
			:created_at
		)`
	id := file.ID(uuid.NewString())
	// Defense in depth: refuse absurdly large files even if a caller bypasses
	// the HTTP layer limits.
	content, err := io.ReadAll(io.LimitReader(reader, file.MaxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > file.MaxUploadBytes {
		return nil, file.ErrFileTooLarge
	}
	filePersistent := filePersistent{
		ID:        string(id),
		Content:   content,
		CreatedAt: time.Now().UTC(),
	}
	_, err = s.q(ctx).NamedExecContext(ctx, query, filePersistent)
	if err != nil {
		return nil, err
	}

	img, _, err := image.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	sizes := []file.ImageSize{
		{
			Width:  uint(img.Bounds().Dx()),
			Height: uint(img.Bounds().Dy()),
			Link: file.Link{
				StorageType: s.GetStorageType(),
				ID:          id,
			},
		},
	}

	return sizes, nil
}

func (s *Storage) GetStorageType() file.StorageType {
	return file.StorageTypePostgres
}
