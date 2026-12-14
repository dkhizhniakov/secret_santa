package handlers

import (
	"io"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	maxAvatarSize     = 5 * 1024 * 1024
	maxUploadBodySize = 6 * 1024 * 1024 // avatar + multipart overhead
)

// allowedImageTypes maps detected content types to file extensions.
var allowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// uploadSem bounds concurrent avatar uploads process-wide (memory/disk/S3 pressure).
var uploadSem = make(chan struct{}, 4)

const uploadSlotWait = 250 * time.Millisecond

// UploadAvatar загружает аватар в S3
func (h *Handler) UploadAvatar(c *gin.Context) {
	timer := time.NewTimer(uploadSlotWait)
	defer timer.Stop()
	select {
	case uploadSem <- struct{}{}:
		defer func() { <-uploadSem }()
	case <-timer.C:
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "Сервис занят, попробуйте позже"})
		return
	case <-c.Request.Context().Done():
		return
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxUploadBodySize)

	file, err := c.FormFile("avatar")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Файл не найден или слишком большой"})
		return
	}

	if file.Size > maxAvatarSize {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Файл слишком большой (макс 5MB)"})
		return
	}

	src, err := file.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Не удалось открыть файл"})
		return
	}
	defer src.Close()

	// Определяем тип по содержимому (magic bytes), а не по заголовкам клиента
	head := make([]byte, 512)
	n, err := io.ReadFull(src, head)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Не удалось прочитать файл"})
		return
	}
	head = head[:n]

	contentType := http.DetectContentType(head)
	ext, ok := allowedImageTypes[contentType]
	if !ok {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Допустимы только изображения JPEG, PNG, WebP или GIF"})
		return
	}

	// multipart.File is an io.ReadSeeker: rewind and stream it to S3 without extra copies
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Не удалось прочитать файл"})
		return
	}

	url, err := h.storage.UploadImage(c.Request.Context(), src, file.Size, ext, contentType)
	if err != nil {
		log.Printf("avatar upload failed: %v", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Не удалось загрузить файл"})
		return
	}

	c.JSON(http.StatusOK, gin.H{"url": url})
}
