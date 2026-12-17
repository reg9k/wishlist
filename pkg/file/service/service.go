package service

import (
	"bytes"
	"context"
	"github.com/grulex/go-wishlist/pkg/file"
	"io"
)

type FileStorage interface {
	GetFileReader(ctx context.Context, fileID file.ID) (io.ReadCloser, error)
	UploadImageFile(ctx context.Context, reader io.Reader) ([]file.ImageSize, error)
	GetStorageType() file.StorageType
}

type Service struct {
	storages map[file.StorageType]FileStorage
	priority []file.StorageType
}

func NewFileService(storagesByPriority []FileStorage) *Service {
	storagesMap := make(map[file.StorageType]FileStorage)
	priority := make([]file.StorageType, 0, len(storagesByPriority))
	for _, s := range storagesByPriority {
		priority = append(priority, s.GetStorageType())
		storagesMap[s.GetStorageType()] = s
	}

	return &Service{
		storages: storagesMap,
		priority: priority,
	}
}

func (s *Service) UploadPhoto(ctx context.Context, reader io.Reader) ([]file.ImageSize, error) {
	// Buffer the input once: storages are tried in priority order and a failed
	// first storage used to leave the second one with an already partially
	// consumed reader. Also enforces the upload size limit.
	content, err := io.ReadAll(io.LimitReader(reader, file.MaxUploadBytes+1))
	if err != nil {
		return nil, err
	}
	if len(content) > file.MaxUploadBytes {
		return nil, file.ErrFileTooLarge
	}

	var lastErr error
	for _, storageType := range s.priority {
		storage, _ := s.storages[storageType]

		sizes, err := storage.UploadImageFile(ctx, bytes.NewReader(content))
		if err != nil {
			lastErr = err
			continue
		}

		return sizes, nil
	}

	return nil, lastErr
}

func (s *Service) Download(ctx context.Context, link file.Link) (io.ReadCloser, error) {
	storage, ok := s.storages[link.StorageType]
	if !ok {
		return nil, file.ErrStorageNotDefined
	}

	return storage.GetFileReader(ctx, link.ID)
}
