package services

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
	"gocloud.dev/blob"

	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

type attachmentRestoreFile struct {
	entry         *zip.File
	key, mimeType string
	row           map[string]any
}

type attachmentRestorePlan struct {
	shared map[string][]map[string]any
	rows   []map[string]any
	files  []attachmentRestoreFile
}

// planAttachmentRestore parses the attachment table once and validates the
// complete thumbnail graph before any upload. Replay uses the same rows,
// preserving the archive read budget.
func planAttachmentRestore(zr *zip.Reader, budget *importReadBudget, manifest Manifest, gid uuid.UUID) (attachmentRestorePlan, error) {
	var plan attachmentRestorePlan
	byID := make(map[string]map[string]any)
	stageID := uuid.NewString()
	count, err := forEachTableJSON(zr, budget, "attachments.json", func(row map[string]any) error {
		id, err := normalizeImportUUID(row["id"])
		if err != nil {
			return fmt.Errorf("attachment ID is not a UUID: %w", err)
		}
		if _, exists := byID[id]; exists {
			return fmt.Errorf("duplicate attachments archive ID %q", id)
		}
		if err := remapArchiveAttachment(row, manifest.GroupID, gid, stageID+"-"+id); err != nil {
			return err
		}
		byID[id] = row
		plan.rows = append(plan.rows, row)
		return nil
	})
	if err != nil {
		return plan, fmt.Errorf("read attachments.json: %w", err)
	}
	if manifest.SchemaVersion >= 2 && count != manifest.Counts[attachmentsTable] {
		return plan, errors.New("row count mismatch for attachments")
	}
	if err := checkArchiveThumbnailGraph(byID); err != nil {
		return plan, err
	}

	plan.shared = make(map[string][]map[string]any)
	shared := map[string]bool{}
	files := make(map[string]*zip.File)
	for _, f := range zr.File {
		if d, ok := strings.CutPrefix(f.Name, receiptDir); ok && manifest.SchemaVersion >= receiptArchiveVersion {
			shared[d] = true
		}
		if name, ok := strings.CutPrefix(f.Name, attachmentsDir); ok && !f.FileInfo().IsDir() {
			files[name] = f
		}
	}
	for id, row := range byID {
		mimeType, _ := row["mime_type"].(string)
		if repo.IsExternalAttachment(mimeType) {
			continue
		}
		digest, _ := row["sha256"].(string)
		if shared[digest] && files[id] == nil {
			plan.shared[digest] = append(plan.shared[digest], row)
			continue
		}
		f := files[id]
		if f == nil {
			return plan, fmt.Errorf("archive is missing evidence for attachment %s", id)
		}
		key, _ := row["path"].(string)
		plan.files = append(plan.files, attachmentRestoreFile{f, key, mimeType, row})
	}
	return plan, nil
}

// Ent records both directions of a thumbnail relationship. Legacy archives
// can omit the back-link, but when present it must point to the same original.
func checkArchiveThumbnailGraph(rows map[string]map[string]any) error {
	for id, row := range rows {
		ref := row["attachment_thumbnail"]
		if ref == nil || ref == "" {
			continue
		}
		peerID, err := normalizeImportUUID(ref)
		if err != nil {
			return fmt.Errorf("invalid attachment thumbnail relationship: %w", err)
		}
		peer, ok := rows[peerID]
		if !ok || (row["type"] == "thumbnail") == (peer["type"] == "thumbnail") {
			return errors.New("invalid attachment thumbnail relationship")
		}
		if row["type"] != "thumbnail" && (peer["attachment_thumbnail"] == nil || peer["attachment_thumbnail"] == "") {
			continue
		}
		back, err := normalizeImportUUID(peer["attachment_thumbnail"])
		if err != nil || back != id {
			return errors.New("invalid attachment thumbnail relationship")
		}
	}
	return nil
}

// Spool the bounded, decoded table data before acquiring the writer. The
// transaction reads validated local row streams and never inflates ZIP data.
func spoolRestoreTables(ctx context.Context, spool string, zr *zip.Reader, budget *importReadBudget, manifest Manifest, total int) error {
	for _, spec := range exportTables {
		if spec.name == attachmentsTable || !spec.includesArchiveTable(manifest) {
			continue
		}
		count, err := spoolRestoreTable(ctx, spool, zr, budget, spec.name, &total)
		if err != nil {
			return fmt.Errorf("read %s.json: %w", spec.name, err)
		}
		if manifest.SchemaVersion >= 2 && count != manifest.Counts[spec.name] {
			return fmt.Errorf("row count mismatch for %s", spec.name)
		}
	}
	return nil
}

func spoolRestoreTable(ctx context.Context, spool string, zr *zip.Reader, budget *importReadBudget, table string, total *int) (int, error) {
	name := table + ".json"
	f, err := os.OpenFile(filepath.Join(spool, name), os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
	if err != nil {
		return 0, err
	}
	enc := json.NewEncoder(f)
	count, err := forEachTableJSON(zr, budget, name, func(row map[string]any) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if *total >= maxImportRowsTotal {
			return fmt.Errorf("import row count exceeds limit %d", maxImportRowsTotal)
		}
		(*total)++
		return enc.Encode(row)
	})
	return count, errors.Join(err, f.Close())
}

func forEachRestoreRow(spool, table string, attachments []map[string]any, fn func(map[string]any) error) error {
	if table == attachmentsTable {
		for _, row := range attachments {
			if err := fn(row); err != nil {
				return err
			}
		}
		return nil
	}
	f, err := os.Open(filepath.Join(spool, table+".json"))
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	dec := json.NewDecoder(f)
	dec.UseNumber()
	for {
		var row map[string]any
		if err := dec.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if err := fn(row); err != nil {
			return err
		}
	}
}

// Reserve cleanup first, then upload immutable keys without a writer lock.
func (s *ExportService) stageAttachmentRestore(ctx context.Context, bucket *blob.Bucket, budget *importReadBudget, files []attachmentRestoreFile) (func(), error) {
	if len(files) == 0 {
		return func() {}, nil
	}
	keys := make([]string, 0, len(files))
	for _, file := range files {
		keys = append(keys, file.key)
	}
	deadline, _ := ctx.Deadline()
	if err := s.repos.Attachments.ReserveStagedFiles(ctx, keys, deadline.Add(storageLeaseGrace)); err != nil {
		return nil, err
	}
	finish := func() {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
		defer cancel()
		if err := s.repos.Attachments.FinishStagedFiles(cleanupCtx, keys); err != nil {
			log.Err(err).Msg("could not schedule early cleanup of restore staging keys")
		}
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			finish()
			return nil, err
		}
		digest := sha256.New()
		size, err := s.restoreBlob(ctx, bucket, budget, file.entry, file.key, file.mimeType, digest)
		if err != nil {
			finish()
			return nil, err
		}
		file.row["sha256"] = hex.EncodeToString(digest.Sum(nil))
		file.row["size"] = size
	}
	return finish, nil
}
