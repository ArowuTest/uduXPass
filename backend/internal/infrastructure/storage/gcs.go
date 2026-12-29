package storage

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	jwtlib "github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"golang.org/x/oauth2/jwt"
)

const storageOrigin = "https://storage.googleapis.com"
const tokenEndpoint = "https://oauth2.googleapis.com/token"

var bucketPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{1,220}[a-z0-9]$`)
var mediaPattern = regexp.MustCompile(`^public-media/[A-Za-z0-9_-]{1,96}/[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}\.(jpg|png|webp|gif|mp4|webm|mov)$`)

// GCSStorage handles public event media only. No bucket permissions are changed.
type GCSStorage struct {
	bucket  string
	baseURL string
	client  *http.Client
}

func NewGCSStorage(bucketName, baseURL string) (*GCSStorage, error) {
	return newGCSStorage(bucketName, baseURL, http.DefaultTransport)
}

func newGCSStorage(bucketName, baseURL string, transport http.RoundTripper) (*GCSStorage, error) {
	bucketName = strings.TrimSpace(bucketName)
	if !bucketPattern.MatchString(bucketName) || strings.Contains(bucketName, "..") {
		return nil, errors.New("invalid GCS bucket")
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = storageOrigin + "/" + bucketName
	}
	u, err := url.Parse(baseURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || strings.ContainsAny(baseURL, "#%") || strings.Contains(u.Path, "..") {
		return nil, errors.New("invalid GCS public media base URL")
	}
	raw := []byte(strings.TrimSpace(os.Getenv("GCS_CREDENTIALS_JSON")))
	if len(raw) == 0 {
		raw, err = os.ReadFile(strings.TrimSpace(os.Getenv("GCS_CREDENTIALS_FILE")))
		if err != nil {
			return nil, errors.New("cannot read GCS service account file")
		}
	}
	var account struct {
		Type     string `json:"type"`
		Email    string `json:"client_email"`
		Key      string `json:"private_key"`
		KeyID    string `json:"private_key_id"`
		TokenURI string `json:"token_uri"`
	}
	if json.Unmarshal(raw, &account) != nil || account.Type != "service_account" || account.Email == "" || account.TokenURI != tokenEndpoint {
		return nil, errors.New("invalid GCS service account configuration")
	}
	if _, err := jwtlib.ParseRSAPrivateKeyFromPEM([]byte(account.Key)); err != nil {
		return nil, errors.New("invalid GCS account key")
	}
	config := jwt.Config{Email: account.Email, PrivateKey: []byte(account.Key), PrivateKeyID: account.KeyID, TokenURL: tokenEndpoint, Scopes: []string{"https://www.googleapis.com/auth/devstorage.read_write"}}
	noRedirect := func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: transport, Timeout: 15 * time.Second, CheckRedirect: noRedirect})
	client := &http.Client{Transport: &oauth2.Transport{Base: transport, Source: config.TokenSource(ctx)}, Timeout: 2 * time.Minute, CheckRedirect: noRedirect}
	return &GCSStorage{bucket: bucketName, baseURL: baseURL, client: client}, nil
}

func (s *GCSStorage) Upload(file multipart.File, h *multipart.FileHeader, folder string) (string, error) {
	if file == nil || h == nil || h.Size <= 0 {
		return "", errors.New("missing media")
	}
	contentType, _, err := mime.ParseMediaType(h.Header.Get("Content-Type"))
	if err != nil {
		return "", errors.New("invalid media type")
	}
	allowed, limit := AllowedImageTypes, int64(MaxImageSize)
	if _, ok := AllowedVideoTypes[contentType]; ok {
		allowed, limit = AllowedVideoTypes, MaxVideoSize
	}
	if err := ValidateFileContent(file, h, allowed, limit); err != nil {
		return "", err
	}
	size, err := file.Seek(0, io.SeekEnd)
	if err != nil || size != h.Size {
		return "", errors.New("media size mismatch")
	}
	if _, err = file.Seek(0, io.SeekStart); err != nil {
		return "", errors.New("cannot rewind media")
	}
	name := "public-media/" + sanitiseStorageFolder(folder) + "/" + uuid.NewString() + allowed[contentType]
	if !mediaPattern.MatchString(name) {
		return "", errors.New("invalid media object name")
	}
	params := url.Values{"uploadType": {"media"}, "name": {name}, "ifGenerationMatch": {"0"}, "fields": {"bucket,name,size"}}
	endpoint := storageOrigin + "/upload/storage/v1/b/" + s.bucket + "/o?" + params.Encode()
	req, err := http.NewRequest(http.MethodPost, endpoint, io.LimitReader(file, size))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", contentType)
	req.ContentLength = size
	resp, err := s.client.Do(req)
	if err != nil {
		return "", errors.New("GCS upload unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GCS upload failed (HTTP %d)", resp.StatusCode)
	}
	var result struct {
		Bucket string `json:"bucket"`
		Name   string `json:"name"`
		Size   int64  `json:"size,string"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8192)).Decode(&result) != nil || result.Bucket != s.bucket || result.Name != name || result.Size != size {
		return "", errors.New("GCS upload confirmation mismatch")
	}
	return s.baseURL + "/" + name, nil
}

func (s *GCSStorage) Delete(publicURL string) error {
	name, ok := strings.CutPrefix(publicURL, s.baseURL+"/")
	if !ok || !mediaPattern.MatchString(name) {
		return errors.New("URL is outside managed public media")
	}
	endpoint := storageOrigin + "/storage/v1/b/" + s.bucket + "/o/" + url.PathEscape(name)
	req, err := http.NewRequest(http.MethodDelete, endpoint, nil)
	if err != nil {
		return err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		return errors.New("GCS deletion unavailable")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("GCS deletion failed (HTTP %d)", resp.StatusCode)
	}
	return nil
}
