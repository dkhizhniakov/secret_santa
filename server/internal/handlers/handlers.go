package handlers

import (
	"context"
	"io"

	"secret-santa/internal/config"

	"github.com/gorilla/websocket"
	"gorm.io/gorm"
)

// AvatarStore stores uploaded avatar images and returns their public URL.
// *storage.S3Storage implements it; tests can supply a fake.
type AvatarStore interface {
	UploadImage(ctx context.Context, file io.ReadSeeker, size int64, ext string, contentType string) (string, error)
}

type Handler struct {
	DB            *gorm.DB
	cfg           *config.Config
	storage       AvatarStore
	Hub           *Hub
	encryptionKey []byte
	upgrader      websocket.Upgrader
}

func New(db *gorm.DB, cfg *config.Config, s3 AvatarStore, hub *Hub) *Handler {
	return &Handler{
		DB:            db,
		cfg:           cfg,
		storage:       s3,
		Hub:           hub,
		encryptionKey: cfg.EncryptionKey,
		upgrader: websocket.Upgrader{
			ReadBufferSize:  1024,
			WriteBufferSize: 1024,
			CheckOrigin:     originChecker(cfg.CorsOrigins, cfg.Env == "production"),
		},
	}
}
