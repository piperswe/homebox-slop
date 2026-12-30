package sources

import (
	"archive/zip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sysadminsmedia/homebox/backend/internal/core/docextract"
	"github.com/sysadminsmedia/homebox/backend/internal/data/attachmentcatalog"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
	"golang.org/x/net/publicsuffix"
)

// Staged describes an attempt-local file. ServerFilename distinguishes a
// Content-Disposition name from a path chosen by the model.
type Staged struct {
	Handle, URL, FinalURL, Filename, MIME, Kind string
	Size                                        int64
	SHA256, Path, Preview                       string
	ServerFilename                              bool
	Category, Title                             string
}

// Refusal is a stable code suitable for a labeled link.
type Refusal string

// RefusedDownload retains intent in request order for fallback links.
type RefusedDownload struct {
	URL, Category, Title, Host string
	Code                       Refusal
}

var (
	// ErrHostNotAllowed identifies a host outside the collection policy.
	ErrHostNotAllowed = errors.New("untrusted download host")
	// ErrTooLarge reports an exhausted file, byte or request allowance.
	ErrTooLarge = errors.New("file cap exceeded")
	// ErrNotAFile identifies an HTML response.
	ErrNotAFile = errors.New("web page returned")
	// ErrSignIn identifies a sign-in wall.
	ErrSignIn = errors.New("sign-in required")
	// ErrWrongType indicates a mismatch with the expected file kind.
	ErrWrongType = errors.New("wrong file type")
	// ErrDamaged indicates an unreadable zip directory.
	ErrDamaged = errors.New("damaged archive")
	errFailed  = errors.New("download failed")
)

var refusals = []struct {
	err      error
	code     Refusal
	sentence string
}{
	{ErrHostNotAllowed, "host", " is not one of the collection's trusted download sites"},
	{ErrTooLarge, "too_large", "Larger than the collection's file cap"},
	{ErrNotAFile, "not_file", "The address returned a web page, not a file"},
	{ErrSignIn, "sign_in", "The file needs a sign-in"},
	{ErrWrongType, "wrong_type", "Not the expected kind of file"},
	{ErrDamaged, "damaged", "The archive is damaged"},
	{ErrRobots, "robots", "Blocked by the site's robots rules"},
	{errFailed, "failed", "The download failed"},
	{nil, "item_cap", "Item size cap reached"},
	{nil, "collection_cap", "The collection's storage limit for archived files is reached"},
	{nil, "no_model_match", "No page tied this file to the exact model"},
	{nil, "not_downloaded", "Not downloaded"},
}

// Sentence renders a refusal using only fixed copy and the checked host.
func (r Refusal) Sentence(host string) string {
	for _, v := range refusals {
		if v.code == r {
			if r == "host" {
				return host + v.sentence
			}
			return v.sentence
		}
	}
	return "The download failed"
}

// PublicHost rejects local names before a host can qualify for a link.
func PublicHost(host string) bool {
	host = normalizeHost(host)
	i := strings.LastIndexByte(host, '.')
	if i <= 0 || net.ParseIP(host) != nil || strings.Contains(host, ":") {
		return false
	}
	_, managed := publicsuffix.PublicSuffix("a." + host[i+1:])
	return managed
}
func normalizeHost(host string) string { return strings.TrimSuffix(strings.ToLower(host), ".") }

// HostAllowed accepts exact domains and their subdomains only.
func HostAllowed(host string, allowed []string) bool {
	host = normalizeHost(host)
	for _, domain := range allowed {
		d := normalizeHost(domain)
		if d != "" && (host == d || strings.HasSuffix(host, "."+d)) {
			return true
		}
	}
	return false
}

// Stager belongs to one sequential tool conversation.
type Stager struct {
	dir                      string
	client                   *Client
	reader                   *Reader
	maxFile, maxTotal, total int64
	count                    int
	files                    map[string]Staged
	refused                  []RefusedDownload
}

// NewStager takes ownership of dir. Never share the page reader's robots
// cache: it may have followed redirects that downloads must refuse.
// Hard ceilings for one staged file and for one attempt's staging directory.
// A caller's limits can lower them and can never raise or remove them.
const (
	HardFileCeiling  int64 = 1 << 30
	HardTotalCeiling int64 = 8 << 30
)

// NewStager stages downloads under dir, bounded by the caller's limits and the hard ceilings.
func NewStager(dir string, client *Client, _ *Reader, maxFile, maxTotal int64) *Stager {
	if maxFile < 1 || maxFile > HardFileCeiling {
		maxFile = HardFileCeiling
	}
	if maxTotal < 1 || maxTotal > HardTotalCeiling {
		maxTotal = HardTotalCeiling
	}
	c := NewPublicClient(10*time.Minute, client.maxBody, client.guard, client.ledger, client.options)
	c.wait = client.wait
	robots := *c
	robots.robotsOnly = true
	return &Stager{dir: dir, client: c, reader: NewReader(&robots, nil), maxFile: maxFile, maxTotal: maxTotal, files: map[string]Staged{}}
}

// Close removes all staged bytes, retaining refusal metadata for escalation.
func (s *Stager) Close() error { clear(s.files); return os.RemoveAll(s.dir) }

// Lookup resolves only handles issued in this attempt.
func (s *Stager) Lookup(handle string) (Staged, bool) { f, ok := s.files[handle]; return f, ok }

// Refusals returns a snapshot in request order.
func (s *Stager) Refusals() []RefusedDownload { return slices.Clone(s.refused) }

// Carry keeps only refusals, never handles or cached robots permissions.
func (s *Stager) Carry(prev *Stager) {
	if prev != nil {
		s.refused = append(s.refused, prev.refused...)
	}
}

// Refused returns the most recent refusal for the requested address.
func (s *Stager) Refused(rawURL string) (Refusal, bool) {
	for _, v := range slices.Backward(s.refused) {
		if v.URL == rawURL {
			return v.Code, true
		}
	}
	return "", false
}

// Download stages a file without a proposed category or title.
func (s *Stager) Download(ctx context.Context, rawURL, expect string, allowed []string) (Staged, error) {
	return s.DownloadFor(ctx, rawURL, expect, allowed, "", "")
}

// DownloadFor also remembers the model's intent if a file cannot be saved.
func (s *Stager) DownloadFor(ctx context.Context, rawURL, expect string, allowed []string, category, title string) (Staged, error) {
	if err := ctx.Err(); err != nil {
		return Staged{}, err
	}
	if err := s.client.guard.Check(rawURL); err != nil {
		return Staged{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil || !PublicHost(req.URL.Hostname()) || req.URL.User != nil || (req.URL.Scheme != "http" && req.URL.Scheme != httpsScheme) {
		return Staged{}, httputil.ErrDestination
	}
	if s.client.guard.Check(title) != nil {
		title = ""
	}
	intent := RefusedDownload{URL: rawURL, Category: category, Title: title, Host: normalizeHost(req.URL.Hostname())}
	f, err := s.stage(req, expect, allowed, &intent)
	if err == nil {
		f.Category, f.Title = category, title
		s.files[f.Handle] = f
		return f, nil
	}
	if ctx.Err() != nil {
		return Staged{}, ctx.Err()
	}
	if errors.Is(err, ErrPrivateOutbound) || errors.Is(err, httputil.ErrDestination) || errors.Is(err, ErrReservation) || errors.Is(err, context.Canceled) {
		return Staged{}, err
	}
	intent.Code = "failed"
	for _, v := range refusals {
		if errors.Is(err, v.err) {
			intent.Code = v.code
			break
		}
	}
	s.refused = append(s.refused, intent)
	if intent.Code == "failed" {
		err = errFailed
	}
	return Staged{Size: f.Size}, err
}

func (s *Stager) stage(req *http.Request, expect string, allowed []string, intent *RefusedDownload) (f Staged, err error) {
	if s.count >= 12 || s.maxTotal > 0 && s.total >= s.maxTotal {
		return f, ErrTooLarge
	}
	s.count++
	limit := s.maxFile
	if left := s.maxTotal - s.total; s.maxTotal > 0 && (limit == 0 || left < limit) {
		limit = left
	}
	hostPolicy := func(u *url.URL) error {
		if !PublicHost(u.Hostname()) {
			return httputil.ErrDestination
		}
		if !HostAllowed(u.Hostname(), allowed) {
			intent.Host = normalizeHost(u.Hostname())
			return ErrHostNotAllowed
		}
		return nil
	}
	// The offline transport refuses requests before it invokes hop checks.
	// Preserve local policy refusals without touching robots or the network.
	if offlineResearch {
		if err := hostPolicy(req.URL); err != nil {
			return f, err
		}
	}
	check := func(ctx context.Context, u *url.URL) error {
		if err := hostPolicy(u); err != nil {
			return err
		}
		return s.reader.allowed(ctx, u)
	}
	var id [8]byte
	rand.Read(id[:])
	f.Handle = hex.EncodeToString(id[:])
	f.Path = filepath.Join(s.dir, f.Handle)
	file, err := os.OpenFile(f.Path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		return f, err
	}
	defer func() {
		if e := file.Close(); err == nil {
			err = e
		}
		if err != nil {
			_ = os.Remove(f.Path)
		}
	}()
	hash := sha256.New()
	//nolint:bodyclose // Stream closes the body before returning metadata.
	resp, n, err := s.client.Stream("download", req, check, io.MultiWriter(file, hash), limit)
	f.Size = n
	s.total += n
	if err != nil {
		return f, err
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return f, ErrSignIn
	default:
		return f, errFailed
	}
	f.SHA256 = hex.EncodeToString(hash.Sum(nil))
	f.URL, f.FinalURL = intent.URL, resp.Request.URL.String()
	f.Filename, f.ServerFilename = downloadName(resp, s.client.guard)
	return f, inspect(req.Context(), file, &f, resp.Header.Get("Content-Type"), expect, s.client.guard)
}

func downloadName(resp *http.Response, g Guard) (string, bool) {
	_, params, _ := mime.ParseMediaType(resp.Header.Get("Content-Disposition"))
	name := params["filename"]
	server := name != ""
	if !server {
		name = resp.Request.URL.Path
	}
	clean, err := attachmentcatalog.Filename(name)
	if err != nil || g.Check(clean) != nil {
		return "download", false
	}
	return clean, server
}

func inspect(ctx context.Context, file *os.File, f *Staged, contentType, expect string, g Guard) error {
	var head [512]byte
	n, err := file.ReadAt(head[:], 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	f.MIME, f.Kind = Sniff(head[:n], f.Filename, contentType)
	if f.MIME == "text/html" {
		return ErrNotAFile
	}
	archiveOK := f.Kind == archiveKind && (expect == installerKind || expect == firmwareKind)
	if f.Kind != expect && !archiveOK {
		return ErrWrongType
	}
	if f.MIME == "application/zip" {
		if err := checkZip(file, f.Size); err != nil {
			return err
		}
	}
	if f.Kind == "pdf" && f.Size <= 8<<20 {
		pdfCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		data, err := io.ReadAll(io.NewSectionReader(file, 0, f.Size))
		if err == nil {
			if text, err := docextract.PDFText(pdfCtx, data, 3); err == nil {
				chars := []rune(text)
				preview := string(chars[:min(len(chars), 2000)])
				if g.Check(preview) == nil {
					f.Preview = preview
				}
			}
		}
	}
	return ctx.Err()
}

// maxZipDirectory bounds the part of an archive its directory may occupy. The
// parser allocates per directory entry, so a byte cap on the file alone does
// not bound its memory.
const (
	maxZipDirectory = 4 << 20
	maxZipEntries   = 20000
)

// checkZip refuses an archive whose directory is larger than the bounds before
// any of it is parsed, then confirms the directory reads.
func checkZip(file io.ReaderAt, size int64) error {
	const eocdLen, maxComment = 22, 65535
	tail := int64(eocdLen + maxComment)
	if tail > size {
		tail = size
	}
	buf := make([]byte, tail)
	if _, err := file.ReadAt(buf, size-tail); err != nil && !errors.Is(err, io.EOF) {
		return ErrDamaged
	}
	at := -1
	for i := len(buf) - eocdLen; i >= 0; i-- {
		if binary.LittleEndian.Uint32(buf[i:]) == 0x06054b50 {
			at = i
			break
		}
	}
	if at < 0 {
		return ErrDamaged
	}
	entries := binary.LittleEndian.Uint16(buf[at+10:])
	dirSize := binary.LittleEndian.Uint32(buf[at+12:])
	dirOffset := binary.LittleEndian.Uint32(buf[at+16:])
	end := size - tail + int64(at)
	// The all-ones values mark a ZIP64 directory, which is only needed past these bounds.
	if entries == 0xffff || dirSize == 0xffffffff || dirOffset == 0xffffffff {
		return ErrDamaged
	}
	if int(entries) > maxZipEntries || dirSize > maxZipDirectory {
		return ErrDamaged
	}
	// The parser reads entries from the stated offset to the end of the file,
	// whatever the stated size says, so the offset itself must be near the end.
	if int64(dirOffset) > end || end-int64(dirOffset) > maxZipDirectory {
		return ErrDamaged
	}
	if _, err := zip.NewReader(file, size); err != nil {
		return ErrDamaged
	}
	return nil
}
