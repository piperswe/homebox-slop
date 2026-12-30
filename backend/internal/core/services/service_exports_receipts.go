package services

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/core/receipts/admit"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

const receiptArchiveVersion = 26
const receiptMIME = "mime_type"
const receiptDir = "receipts/"
const receiptTable = "receipts"
const receiptLinks = "receipt_attachments"

var receiptArchiveTables = []tableSpec{
	{name: receiptTable, firstVersion: receiptArchiveVersion, scope: garageExportGroupScope, pkCol: "id", groupCols: []string{"group_id"}},
	{name: receiptLinks, firstVersion: receiptArchiveVersion, scope: garageExportGroupScope, pkCol: "id", groupCols: []string{"group_id"}, fkCols: map[string]string{"receipt_id": receiptTable, archiveAttachmentColumn: attachmentsTable}},
}

func retainReceiptOriginal(row map[string]any) {
	for k := range row {
		switch k {
		case "id", "created_at", "sha256", "filename", receiptMIME, "size":
		default:
			delete(row, k)
		}
	}
}

func fillSharedDigests(attachments, originals []map[string]any) {
	byPath := make(map[string]string, len(originals))
	for _, r := range originals {
		path, _ := r["storage_path"].(string)
		byPath[path], _ = r["sha256"].(string)
	}
	for _, a := range attachments {
		path, _ := a["path"].(string)
		if d := byPath[path]; path != "" && d != "" {
			a["sha256"] = d
		}
	}
}

func receiptEvidence(files []exportEvidence, rows []map[string]any) []exportEvidence {
	digests := map[string]bool{}
	for _, row := range rows {
		digest, _ := row["sha256"].(string)
		digests[digest] = true
		path, _ := row["storage_path"].(string)
		mime, _ := row[receiptMIME].(string)
		files = append(files, exportEvidence{id: digest, path: path, mimeType: mime, original: true})
		retainReceiptOriginal(row)
	}
	return slices.DeleteFunc(files, func(f exportEvidence) bool { return !f.original && digests[f.digest] })
}

type receiptRestore struct {
	rows        map[string]map[string]any
	files       map[string]repo.EnrichBlob
	attachments map[string]string
	ids         map[string]string
}

var errReceiptArchive = errors.New("invalid receipt original in archive")

func readReceiptEntry(ctx context.Context, budget *importReadBudget, f *zip.File, row map[string]any) ([]byte, error) {
	if f == nil {
		return nil, errReceiptArchive
	}
	r, err := budget.open(f, admit.MaxBytes)
	if err != nil {
		return nil, errReceiptArchive
	}
	defer func() { _ = r.Close() }()
	data, err := io.ReadAll(io.LimitReader(r, admit.MaxBytes+1))
	sum := sha256.Sum256(data)
	num, ok := row["size"].(json.Number)
	size, e := num.Int64()
	if err != nil || !ok || e != nil || size != int64(len(data)) || hex.EncodeToString(sum[:]) != row["sha256"] {
		return nil, errReceiptArchive
	}
	filename, _ := row["filename"].(string)
	_, mime, name, err := admit.Receipt(ctx, data, filename)
	if err != nil {
		return nil, errReceiptArchive
	}
	retainReceiptOriginal(row)
	row["filename"], row[receiptMIME], row["updated_at"], row["state"] = name, mime, row["created_at"], "uploaded"
	return data, nil
}

func (s *ExportService) stageReceipts(ctx context.Context, zr *zip.Reader, budget *importReadBudget, spool string, mf Manifest, gid uuid.UUID, p *receiptRestore, shared map[string][]map[string]any) error {
	if mf.SchemaVersion < receiptArchiveVersion {
		return nil
	}
	*p = receiptRestore{map[string]map[string]any{}, map[string]repo.EnrichBlob{}, map[string]string{}, map[string]string{}}
	entries := map[string]*zip.File{}
	for _, f := range zr.File {
		if d, ok := strings.CutPrefix(f.Name, receiptDir); ok {
			entries[d] = f
		}
	}
	err := forEachRestoreRow(spool, receiptTable, nil, func(row map[string]any) error {
		digest, _ := row["sha256"].(string)
		id, err := normalizeImportUUID(row["id"])
		if err != nil || p.rows[digest] != nil || p.ids[id] != "" || len(digest) != 64 {
			return errReceiptArchive
		}
		p.rows[digest] = row
		p.ids[id] = digest
		return nil
	})
	if err != nil {
		return err
	}
	if len(entries) != len(p.rows) {
		return errReceiptArchive
	}
	deadline, _ := ctx.Deadline()
	for _, digest := range slices.Sorted(maps.Keys(p.rows)) {
		data, err := readReceiptEntry(ctx, budget, entries[digest], p.rows[digest])
		if err != nil {
			return err
		}
		b, err := s.repos.Attachments.StageReceiptFile(ctx, gid, bytes.NewReader(data), deadline)
		if err != nil {
			return err
		}
		p.files[digest] = b
	}
	// Attachment validation drops untrusted digests. Reapply only those
	// whose shared originals were admitted and verified above.
	for d, rows := range shared {
		b, ok := p.files[d]
		if !ok {
			return errReceiptArchive
		}
		for _, a := range rows {
			a["sha256"] = b.SHA256()
			a["size"] = b.Size()
		}
	}

	return nil
}

func (p *receiptRestore) publish(ctx context.Context, tx *sql.Tx, driver string, gid uuid.UUID, attachments []map[string]any) error {
	if len(p.files) == 0 {
		return nil
	}
	now := time.Now().UTC()
	q := rebindPlaceholders("INSERT INTO receipt_directory_revisions (id, created_at, updated_at, group_id, revision) VALUES (?, ?, ?, ?, 1) ON CONFLICT (group_id) DO UPDATE SET revision = receipt_directory_revisions.revision + 1, updated_at = excluded.updated_at", driver)
	if _, err := tx.ExecContext(ctx, q, uuid.NewString(), now, now, gid.String()); err != nil {
		return err
	}
	for digest, b := range p.files {
		path, err := repo.PublishRestoredBlob(ctx, tx, driver, b)
		if err != nil {
			return err
		}
		p.rows[digest]["storage_path"] = path
	}
	for _, a := range attachments {
		mime, _ := a[receiptMIME].(string)
		if repo.IsExternalAttachment(mime) {
			continue
		}
		d, _ := a["sha256"].(string)
		r := p.rows[d]
		if r == nil {
			continue
		}
		id, err := normalizeImportUUID(a["id"])
		if err != nil {
			return err
		}
		a["path"], a["size"] = r["storage_path"], r["size"]
		p.attachments[id] = d
	}
	return nil
}

func (p *receiptRestore) prepare(table string, row map[string]any) bool {
	switch table {
	case receiptTable:
		d, _ := row["sha256"].(string)
		clear(row)
		maps.Copy(row, p.rows[d])
		row[archiveGroupColumn] = nil
	case receiptLinks:
		id, _ := normalizeImportUUID(row["receipt_id"])
		a, _ := normalizeImportUUID(row[archiveAttachmentColumn])
		return p.ids[id] != "" && p.ids[id] == p.attachments[a]
	}
	return true
}

func remapReceiptSource(row map[string]any, ids archiveRowIDs) {
	raw, _ := row["source"].(string)
	if !strings.Contains(raw, "receiptId") {
		return
	}
	var src map[string]json.RawMessage
	if json.Unmarshal([]byte(raw), &src) != nil {
		row["source"] = ""
		return
	}
	var old string
	_ = json.Unmarshal(src["receiptId"], &old)
	delete(src, "receiptId")
	if id, ok := ids[receiptTable][old]; ok {
		src["receiptId"], _ = json.Marshal(id)
	}
	data, _ := json.Marshal(src)
	row["source"] = string(data)
}

func (p *receiptRestore) abandon(ctx context.Context, files *repo.AttachmentRepo) {
	for _, b := range p.files {
		files.AbandonEnrichFile(ctx, b)
	}
}
