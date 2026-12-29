package storage

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type testGCSTransport func(*http.Request) (*http.Response, error)

func (f testGCSTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func gcsResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}

func TestGCSMediaContract(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(map[string]string{"type": "service_account", "client_email": "media@example.test", "private_key": string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), "token_uri": tokenEndpoint})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GCS_CREDENTIALS_JSON", string(raw))
	data := append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...)
	var name string
	var tokens, writes, deletes int
	transport := testGCSTransport(func(r *http.Request) (*http.Response, error) {
		if r.Body != nil {
			defer func() { _ = r.Body.Close() }()
		}
		if r.URL.String() == tokenEndpoint {
			tokens++
			if r.Method != "POST" || r.PostFormValue("assertion") == "" {
				t.Fatal("expected signed service account exchange")
			}
			return gcsResponse(200, `{"access_token":"fixture","token_type":"Bearer","expires_in":3600}`), nil
		}
		if r.URL.Scheme != "https" || r.URL.Host != "storage.googleapis.com" || r.Header.Get("Authorization") != "Bearer fixture" {
			t.Fatal("unexpected media destination or authentication")
		}
		switch r.Method {
		case http.MethodPost:
			writes++
			query := r.URL.Query()
			name = query.Get("name")
			body, err := io.ReadAll(r.Body)
			if err != nil || !bytes.Equal(body, data) || r.ContentLength != int64(len(data)) || r.Header.Get("Content-Type") != "image/png" || r.URL.Path != "/upload/storage/v1/b/event-media/o" || query.Get("ifGenerationMatch") != "0" || query.Get("uploadType") != "media" || !strings.HasPrefix(name, "public-media/events/") || !strings.HasSuffix(name, ".png") {
				t.Fatal("invalid media upload")
			}
			if writes == 2 {
				return gcsResponse(200, `{"name":"other"}`), nil
			}
			if writes == 3 {
				return gcsResponse(412, "internal provider details"), nil
			}
			return gcsResponse(200, fmt.Sprintf(`{"name":%q,"bucket":"event-media","size":"%d"}`, name, len(data))), nil
		case http.MethodDelete:
			deletes++
			if r.URL.EscapedPath() != "/storage/v1/b/event-media/o/"+strings.ReplaceAll(name, "/", "%2F") {
				t.Fatal("incorrect object deletion")
			}
			return gcsResponse([]int{204, 404, 403}[deletes-1], ""), nil
		}
		t.Fatal("unexpected request")
		return nil, nil
	})
	store, err := newGCSStorage("event-media", "https://media.example.test/public/", transport)
	if err != nil {
		t.Fatal(err)
	}
	upload := func(body []byte, size int64) (string, error) {
		return store.Upload(testMultipartFile{bytes.NewReader(body)}, testHeader("input.exe", "image/png", size), "events")
	}
	if _, err := upload([]byte("bad"), 3); err == nil {
		t.Fatal("invalid content accepted")
	}
	if _, err := upload(data, 1); err == nil || writes != 0 {
		t.Fatal("mismatched size accepted")
	}
	link, err := upload(data, int64(len(data)))
	if err != nil || link != "https://media.example.test/public/"+name {
		t.Fatalf("upload failed: %v", err)
	}
	for _, bad := range []string{link + "?alt=media", link + "#frag", link + "/..", strings.Replace(link, "public-media", "private", 1), strings.Replace(link, "media.example.test", "other.example.test", 1), "https://media.example.test/public/../" + name} {
		if store.Delete(bad) == nil {
			t.Fatal("invalid delete accepted")
		}
	}
	if deletes != 0 {
		t.Fatal("unexpected provider request")
	}
	if store.Delete(link) != nil || store.Delete(link) != nil || store.Delete(link) == nil {
		t.Fatal("delete response handling failed")
	}
	for i := 0; i < 2; i++ {
		if uri, err := upload(data, int64(len(data))); err == nil || uri != "" || strings.Contains(err.Error(), "internal provider details") {
			t.Fatal("false success or leaked provider response")
		}
	}
	if tokens != 1 || writes != 3 || deletes != 3 {
		t.Fatal("unexpected provider call counts")
	}
	file := filepath.Join(t.TempDir(), "account.json")
	if err := os.WriteFile(file, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GCS_CREDENTIALS_JSON", "")
	t.Setenv("GCS_CREDENTIALS_FILE", file)
	fallback, err := newGCSStorage("event-media", "", transport)
	if err != nil || fallback.baseURL != storageOrigin+"/event-media" {
		t.Fatal("credential file or default media URL failed")
	}
}

func TestGCSRejectsIncorrectConfiguration(t *testing.T) {
	t.Setenv("GCS_CREDENTIALS_FILE", "")
	for _, value := range []string{"", "invalid", `{"type":"authorized_user"}`, `{"type":"service_account","client_email":"a@example.test","token_uri":"https://other.example.test"}`, `{"type":"service_account","client_email":"a@example.test","token_uri":"https://oauth2.googleapis.com/token","private_key":"bad"}`} {
		t.Setenv("GCS_CREDENTIALS_JSON", value)
		if _, err := NewGCSStorage("event-media", ""); err == nil {
			t.Fatal("invalid credentials accepted")
		}
	}
}
