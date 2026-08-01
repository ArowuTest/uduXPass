// Package handlers — UploadHandler handles media file uploads.
// Supports images (JPEG, PNG, WebP, GIF) and videos (MP4, WebM, MOV).
// Files are validated for type and size before being passed to the StorageProvider.
package handlers

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/uduxpass/backend/internal/infrastructure/storage"
)

// UploadHandler handles file upload requests.
type UploadHandler struct {
	store storage.StorageProvider
}

func NewUploadHandler(store storage.StorageProvider) *UploadHandler {
	return &UploadHandler{store: store}
}

type UploadResponse struct {
	Success  bool   `json:"success"`
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	MimeType string `json:"mime_type"`
}

const multipartEnvelopeAllowance int64 = 1 * 1024 * 1024

func (h *UploadHandler) UploadMedia(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, storage.MaxVideoSize+multipartEnvelopeAllowance)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			c.JSON(http.StatusRequestEntityTooLarge, gin.H{"success": false, "error": "Upload exceeds the maximum request size"})
			return
		}
		c.JSON(http.StatusBadRequest, gin.H{
			"success": false,
			"error":   "No file provided",
			"message": "Include a 'file' field in your multipart/form-data request",
		})
		return
	}

	contentType := fileHeader.Header.Get("Content-Type")
	if idx := strings.Index(contentType, ";"); idx != -1 {
		contentType = strings.TrimSpace(contentType[:idx])
	}

	isImage := false
	isVideo := false
	if _, ok := storage.AllowedImageTypes[contentType]; ok {
		isImage = true
	} else if _, ok := storage.AllowedVideoTypes[contentType]; ok {
		isVideo = true
	}
	if !isImage && !isVideo {
		c.JSON(http.StatusUnprocessableEntity, gin.H{
			"success": false,
			"error":   "Unsupported file type",
			"message": "Accepted image types: JPEG, PNG, WebP, GIF. Accepted video types: MP4, WebM, MOV.",
		})
		return
	}

	file, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Failed to read uploaded file",
		})
		return
	}
	defer func() { _ = file.Close() }()

	if isImage {
		if err := storage.ValidateFileContent(file, fileHeader, storage.AllowedImageTypes, storage.MaxImageSize); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"success": false,
				"error":   "File validation failed",
				"message": err.Error(),
			})
			return
		}
	} else {
		if err := storage.ValidateFileContent(file, fileHeader, storage.AllowedVideoTypes, storage.MaxVideoSize); err != nil {
			c.JSON(http.StatusUnprocessableEntity, gin.H{
				"success": false,
				"error":   "File validation failed",
				"message": err.Error(),
			})
			return
		}
	}

	folder := sanitiseFolder(c.DefaultPostForm("folder", "events"))
	publicURL, err := h.store.Upload(file, fileHeader, folder)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Upload failed",
			"message": "The file could not be stored",
		})
		return
	}

	c.JSON(http.StatusCreated, UploadResponse{
		Success: true, URL: publicURL, Filename: fileHeader.Filename,
		Size: fileHeader.Size, MimeType: contentType,
	})
}

// DeleteMedia accepts one strict JSON object. The storage adapter remains the
// authority for bucket/path ownership, while this boundary rejects ambiguous,
// relative, credential-bearing or malformed URLs before they reach it.
func (h *UploadHandler) DeleteMedia(c *gin.Context) {
	var body struct {
		URL string `json:"url" validate:"required,max=2048"`
	}
	if err := BindStrictJSON(c, &body); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "a valid url field is required"})
		return
	}
	body.URL = strings.TrimSpace(body.URL)
	parsed, err := url.Parse(body.URL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" || parsed.User != nil || parsed.Fragment != "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "error": "url must be an absolute HTTP(S) media URL without credentials or fragments"})
		return
	}
	if err := h.store.Delete(body.URL); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{
			"success": false,
			"error":   "Delete failed",
			"message": "The file could not be deleted",
		})
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "File deleted successfully"})
}

func sanitiseFolder(folder string) string {
	folder = strings.TrimSpace(folder)
	if folder == "" {
		return "events"
	}
	var b strings.Builder
	for _, r := range folder {
		switch {
		case r >= 'a' && r <= 'z':
			b.WriteRune(r)
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r)
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '-' || r == '_':
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "events"
	}
	return b.String()
}
