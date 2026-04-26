// Package storage provides a pluggable file storage abstraction.
// Currently ships with LocalStorage (files on disk, served as static assets).
// To switch to GCP Cloud Storage in production, implement the StorageProvider
// interface in a new gcs.go file and set STORAGE_PROVIDER=gcs in your env.
package storage

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
)

// StorageProvider defines the contract for file storage backends.
// Implementations: LocalStorage (default), GCSStorage (production).
type StorageProvider interface {
	// Upload saves the file and returns its public URL.
	Upload(file multipart.File, header *multipart.FileHeader, folder string) (string, error)
	// Delete removes a file by its public URL.
	Delete(publicURL string) error
}

// AllowedImageTypes lists MIME types accepted for event images.
var AllowedImageTypes = map[string]string{
	"image/jpeg": ".jpg",
	"image/png":  ".png",
	"image/webp": ".webp",
	"image/gif":  ".gif",
}

// AllowedVideoTypes lists MIME types accepted for promo videos.
var AllowedVideoTypes = map[string]string{
	"video/mp4":       ".mp4",
	"video/webm":      ".webm",
	"video/quicktime": ".mov",
}

const (
	MaxImageSize = 10 * 1024 * 1024  // 10 MB
	MaxVideoSize = 100 * 1024 * 1024 // 100 MB
)

// ValidateFile checks MIME type and size constraints.
func ValidateFile(header *multipart.FileHeader, allowedTypes map[string]string, maxSize int64) error {
	if header.Size > maxSize {
		return fmt.Errorf("file size %d bytes exceeds maximum of %d bytes", header.Size, maxSize)
	}
	contentType := header.Header.Get("Content-Type")
	// Normalise: strip charset suffix if present
	if idx := strings.Index(contentType, ";"); idx != -1 {
		contentType = strings.TrimSpace(contentType[:idx])
	}
	if _, ok := allowedTypes[contentType]; !ok {
		allowed := make([]string, 0, len(allowedTypes))
		for k := range allowedTypes {
			allowed = append(allowed, k)
		}
		return fmt.Errorf("content type %q is not allowed; accepted: %s", contentType, strings.Join(allowed, ", "))
	}
	return nil
}

// ValidateFileContent validates the declared MIME type and the file signature.
func ValidateFileContent(file multipart.File, header *multipart.FileHeader, allowedTypes map[string]string, maxSize int64) error {
	if err := ValidateFile(header, allowedTypes, maxSize); err != nil {
		return err
	}

	contentType := header.Header.Get("Content-Type")
	if idx := strings.Index(contentType, ";"); idx != -1 {
		contentType = strings.TrimSpace(contentType[:idx])
	}

	buf := make([]byte, 512)
	n, err := file.Read(buf)
	if err != nil && err != io.EOF {
		return fmt.Errorf("failed to inspect file content: %w", err)
	}
	if seeker, ok := file.(io.Seeker); ok {
		if _, err := seeker.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("failed to reset uploaded file: %w", err)
		}
	}

	if n == 0 {
		return fmt.Errorf("file is empty")
	}

	detected := detectMediaType(buf[:n])
	if !mediaTypeMatches(contentType, detected) {
		return fmt.Errorf("file content %q does not match declared content type %q", detected, contentType)
	}
	return nil
}

func detectMediaType(sample []byte) string {
	if len(sample) >= 12 && bytes.Equal(sample[0:4], []byte("RIFF")) && bytes.Equal(sample[8:12], []byte("WEBP")) {
		return "image/webp"
	}
	if len(sample) >= 4 && bytes.Equal(sample[0:4], []byte{0x1A, 0x45, 0xDF, 0xA3}) {
		return "video/webm"
	}
	if len(sample) >= 12 && bytes.Equal(sample[4:8], []byte("ftyp")) {
		brand := string(sample[8:12])
		if strings.HasPrefix(brand, "qt") {
			return "video/quicktime"
		}
		return "video/mp4"
	}
	return http.DetectContentType(sample)
}

func mediaTypeMatches(declared, detected string) bool {
	if declared == detected {
		return true
	}
	if declared == "image/jpg" && detected == "image/jpeg" {
		return true
	}
	if declared == "video/mp4" && detected == "video/quicktime" {
		return true
	}
	if declared == "video/quicktime" && detected == "video/mp4" {
		return true
	}
	return false
}

// generateFilename creates a collision-resistant filename preserving the extension.
func generateFilename(header *multipart.FileHeader) string {
	ct := header.Header.Get("Content-Type")
	if idx := strings.Index(ct, ";"); idx != -1 {
		ct = strings.TrimSpace(ct[:idx])
	}
	ext := ".bin"
	if e, ok := AllowedImageTypes[ct]; ok {
		ext = e
	} else if e, ok := AllowedVideoTypes[ct]; ok {
		ext = e
	}
	return fmt.Sprintf("%d-%s%s", time.Now().UnixMilli(), uuid.New().String()[:8], ext)
}

// ─── LocalStorage ─────────────────────────────────────────────────────────────

// LocalStorage stores files on the local filesystem and serves them via a
// static file handler mounted at /uploads/.
// In production, replace with GCSStorage by setting STORAGE_PROVIDER=gcs.
type LocalStorage struct {
	// BaseDir is the absolute path to the directory where uploads are stored.
	BaseDir string
	// BaseURL is the public URL prefix used to construct file URLs,
	// e.g. "http://localhost:3000/uploads".
	BaseURL string
}

// NewLocalStorage creates a LocalStorage instance, creating BaseDir if needed.
func NewLocalStorage(baseDir, baseURL string) (*LocalStorage, error) {
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return nil, fmt.Errorf("storage: failed to create upload directory %s: %w", baseDir, err)
	}
	return &LocalStorage{BaseDir: baseDir, BaseURL: strings.TrimRight(baseURL, "/")}, nil
}

// Upload saves the multipart file to disk and returns its public URL.
func (s *LocalStorage) Upload(file multipart.File, header *multipart.FileHeader, folder string) (string, error) {
	folder = sanitiseStorageFolder(folder)
	dir := filepath.Join(s.BaseDir, folder)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return "", fmt.Errorf("storage: failed to create folder %s: %w", folder, err)
	}

	filename := generateFilename(header)
	destPath := filepath.Join(dir, filename)

	dst, err := os.Create(destPath)
	if err != nil {
		return "", fmt.Errorf("storage: failed to create file: %w", err)
	}
	defer func() { _ = dst.Close() }()

	if _, err := io.Copy(dst, file); err != nil {
		return "", fmt.Errorf("storage: failed to write file: %w", err)
	}

	publicURL := fmt.Sprintf("%s/%s/%s", s.BaseURL, folder, filename)
	return publicURL, nil
}

// Delete removes the file identified by its public URL.
func (s *LocalStorage) Delete(publicURL string) error {
	// Strip base URL prefix to get relative path
	rel := strings.TrimPrefix(publicURL, s.BaseURL+"/")
	if rel == publicURL {
		return fmt.Errorf("storage: URL %q does not belong to this storage provider", publicURL)
	}
	cleanRel := filepath.Clean(rel)
	if strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
		return fmt.Errorf("storage: invalid file path")
	}
	baseDir, err := filepath.Abs(s.BaseDir)
	if err != nil {
		return fmt.Errorf("storage: failed to resolve base path: %w", err)
	}
	fullPath, err := filepath.Abs(filepath.Join(baseDir, cleanRel))
	if err != nil {
		return fmt.Errorf("storage: failed to resolve file path: %w", err)
	}
	if fullPath != baseDir && !strings.HasPrefix(fullPath, baseDir+string(os.PathSeparator)) {
		return fmt.Errorf("storage: invalid file path")
	}
	if err := os.Remove(fullPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("storage: failed to delete %s: %w", fullPath, err)
	}
	return nil
}

func sanitiseStorageFolder(folder string) string {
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
	cleaned := b.String()
	if cleaned == "" {
		return "events"
	}
	return cleaned
}
