package services

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"mime"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/garage"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
	"gocloud.dev/blob"
)

const buyerMaxFileBytes int64 = 30 << 20

type GarageBuyerDownload struct {
	garage.BuyerHistorySelection
	PreviewToken string `json:"previewToken"`
}

type garageBuyerFile struct {
	key, path string
}

func (s *GarageService) GarageBuyerHistory(ctx Context, itemID uuid.UUID, in garage.BuyerHistorySelection, now time.Time) (garage.BuyerHistory, error) {
	out, _, err := s.buyerHistory(ctx, itemID, in, now)
	return out, err
}

func (s *GarageService) buyerHistory(ctx Context, itemID uuid.UUID, in garage.BuyerHistorySelection, now time.Time) (garage.BuyerHistory, []garageBuyerFile, error) {
	if in.Identifiers && IsWorkloadIdentityAuth(ctx) {
		return garage.BuyerHistory{}, nil, ErrVehicleIdentifiers
	}
	source, attachments, err := s.repos.Garage.BuyerHistory(ctx, ctx.GID, itemID, in, now)
	if err != nil {
		return garage.BuyerHistory{}, nil, err
	}
	keys := make(map[uuid.UUID]string, len(attachments))
	source.Files = make(map[uuid.UUID]garage.BuyerFile, len(attachments))
	for _, file := range attachments {
		if repo.IsExternalAttachment(file.MimeType) {
			return garage.BuyerHistory{}, nil, fmt.Errorf("%w: selected attachment %s is an external link, not a stored original", garage.ErrOwnershipCost, file.ID)
		}
		key, err := s.repos.Attachments.AttachmentBlobKey(ctx.GID, file.Path, file.MimeType)
		if err != nil || key == "" {
			return garage.BuyerHistory{}, nil, fmt.Errorf("%w: selected attachment %s is not an available stored original", garage.ErrOwnershipCost, file.ID)
		}
		keys[file.ID] = key
		source.Files[file.ID] = garage.BuyerFile{Name: file.Title, PrintPath: buyerFilePath(in.AttachmentIDs, file.ID, file.MimeType)}
	}
	out, err := garage.RedactBuyerHistory(source, in)
	if err != nil {
		return out, nil, err
	}
	originals := make([]string, 0, len(keys))
	files := make([]garageBuyerFile, 0, len(keys))
	for _, id := range in.AttachmentIDs {
		originals = append(originals, keys[id])
		files = append(files, garageBuyerFile{key: keys[id], path: source.Files[id].PrintPath})
	}
	out.PreviewToken, err = garage.BuyerPreviewToken(out, originals)
	return out, files, err
}

func buyerFilePath(ids []uuid.UUID, id uuid.UUID, mimeType string) string {
	mediaType, _, err := mime.ParseMediaType(mimeType)
	ext := map[string]string{"application/pdf": ".pdf", "image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "text/plain": ".txt"}[mediaType]
	if err != nil || ext == "" {
		ext = ".bin"
	}
	for i, selected := range ids {
		if id == selected {
			return fmt.Sprintf("attachments/file-%02d%s", i+1, ext)
		}
	}
	return ""
}

func (s *GarageService) GarageBuyerExport(ctx Context, itemID uuid.UUID, in GarageBuyerDownload, now time.Time) (content []byte, name, contentType string, err error) {
	report, files, err := s.buyerHistory(ctx, itemID, in.BuyerHistorySelection, now)
	if err != nil {
		return nil, "", "", err
	}
	if report.PreviewToken != in.PreviewToken {
		return nil, "", "", fmt.Errorf("%w: preview the current redaction before downloading", repo.ErrServiceRevision)
	}
	var buffer bytes.Buffer
	if len(files) == 0 {
		err = garage.WriteBuyerHistoryHTML(&buffer, report)
		return buffer.Bytes(), "service-history.html", "text/html; charset=utf-8", err
	}
	if err := s.writeBuyerZIP(ctx, &buffer, report, files); err != nil {
		return nil, "", "", err
	}
	return buffer.Bytes(), "service-history.zip", "application/zip", nil
}

func (s *GarageService) writeBuyerZIP(ctx Context, output io.Writer, report garage.BuyerHistory, files []garageBuyerFile) error {
	bucket, err := blob.OpenBucket(ctx, s.repos.Attachments.GetConnString())
	if err != nil {
		return err
	}
	defer func() { _ = bucket.Close() }()
	writer := zip.NewWriter(output)
	page, err := writer.Create("service-history.html")
	if err != nil {
		return err
	}
	if err := garage.WriteBuyerHistoryHTML(page, report); err != nil {
		return err
	}
	remaining := buyerMaxFileBytes
	for _, file := range files {
		attachment, err := writer.Create(file.path)
		if err != nil {
			return err
		}
		reader, err := bucket.NewReader(ctx, file.key, nil)
		if err != nil {
			return fmt.Errorf("%w: a selected original is unavailable", garage.ErrOwnershipCost)
		}
		written, err := io.Copy(attachment, io.LimitReader(reader, remaining+1))
		closeErr := reader.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		remaining -= written
		if remaining < 0 {
			return fmt.Errorf("%w: selected attachments exceed the download limit", garage.ErrOwnershipCost)
		}
	}
	return writer.Close()
}
