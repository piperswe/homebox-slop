package sources

import (
	"bytes"
	"mime"
	"net/http"
	"path"
	"strings"
)

const archiveKind = "archive"
const imageKind = "image"
const installerKind = "installer"
const firmwareKind = "firmware"
const binaryMIME = "application/octet-stream"

// Sniff classifies a prefix without opening or executing the payload.
func Sniff(head []byte, filename, contentType string) (string, string) {
	media, _, _ := mime.ParseMediaType(contentType)
	prefix := bytes.ToLower(bytes.TrimSpace(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf"))))
	if media == "text/html" || bytes.HasPrefix(prefix, []byte("<html")) || bytes.HasPrefix(prefix, []byte("<!doctype html")) {
		return "text/html", "other"
	}
	for _, sig := range signatures {
		if bytes.HasPrefix(head, []byte(sig.magic)) {
			return sig.mime, sig.kind
		}
	}
	if len(head) >= 262 && string(head[257:262]) == "ustar" {
		return "application/x-tar", archiveKind
	}
	if len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP" {
		return "image/webp", imageKind
	}
	switch strings.ToLower(path.Ext(filename)) {
	case ".dmg":
		return "application/x-apple-diskimage", installerKind
	case ".bin", ".hex", ".img", ".fw", ".rom", ".cap", ".uf2", ".dfu":
		return binaryMIME, firmwareKind
	}
	if strings.HasPrefix(http.DetectContentType(head), "text/plain") && len(head) > 0 {
		return "text/plain", "text"
	}
	return binaryMIME, "other"
}

var signatures = []struct{ magic, mime, kind string }{
	{"%PDF-", "application/pdf", "pdf"},
	{"PK\x03\x04", "application/zip", archiveKind},
	{"PK\x05\x06", "application/zip", archiveKind},
	{"PK\x07\x08", "application/zip", archiveKind},
	{"7z\xbc\xaf\x27\x1c", "application/x-7z-compressed", archiveKind},
	{"Rar!\x1a\x07", "application/vnd.rar", archiveKind},
	{"\x1f\x8b", "application/gzip", archiveKind},
	{"\xfd7zXZ\x00", "application/x-xz", archiveKind},
	{"MZ", "application/vnd.microsoft.portable-executable", installerKind},
	{"\xd0\xcf\x11\xe0\xa1\xb1\x1a\xe1", "application/x-msi", installerKind},
	{"xar!", "application/x-xar", installerKind},
	{"!<arch>", "application/vnd.debian.binary-package", installerKind},
	{"\xed\xab\xee\xdb", "application/x-rpm", installerKind},
	{"\x89PNG\r\n\x1a\n", "image/png", imageKind},
	{"\xff\xd8\xff", "image/jpeg", imageKind},
	{"GIF87a", "image/gif", imageKind},
	{"GIF89a", "image/gif", imageKind},
}
