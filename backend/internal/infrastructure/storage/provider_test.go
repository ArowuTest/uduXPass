package storage

import (
	"bytes"
	"mime/multipart"
	"net/textproto"
	"testing"
)

type testMultipartFile struct {
	*bytes.Reader
}

func (f testMultipartFile) Close() error {
	return nil
}

func testHeader(filename, contentType string, size int64) *multipart.FileHeader {
	return &multipart.FileHeader{
		Filename: filename,
		Header: textproto.MIMEHeader{
			"Content-Type": []string{contentType},
		},
		Size: size,
	}
}

func TestValidateFileContentRejectsSpoofedImage(t *testing.T) {
	body := []byte("not an image")
	file := testMultipartFile{Reader: bytes.NewReader(body)}
	header := testHeader("ticket.png", "image/png", int64(len(body)))

	err := ValidateFileContent(file, header, AllowedImageTypes, MaxImageSize)
	if err == nil {
		t.Fatal("expected spoofed image content to be rejected")
	}
}

func TestValidateFileContentAcceptsPNGSignature(t *testing.T) {
	body := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, bytes.Repeat([]byte{0}, 64)...)
	file := testMultipartFile{Reader: bytes.NewReader(body)}
	header := testHeader("ticket.anything", "image/png", int64(len(body)))

	if err := ValidateFileContent(file, header, AllowedImageTypes, MaxImageSize); err != nil {
		t.Fatalf("expected PNG content to be accepted: %v", err)
	}
}
