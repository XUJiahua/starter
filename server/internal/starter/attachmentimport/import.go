// Package attachmentimport is offline-only. It never infers tenant/owner from
// legacy rows and never fetches URLs, rewrites source records or deletes files.
package attachmentimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxBatchBytes = 25 * 1024 * 1024
const Format = "starter-attachment-import/v1"

type Entry struct {
	LegacyID  int64  `json:"legacyId"`
	Key       string `json:"key"`
	TenantID  string `json:"tenantId"`
	OwnerID   string `json:"ownerId"`
	Name      string `json:"name"`
	SizeBytes int64  `json:"sizeBytes"`
	SHA256    string `json:"sha256"`
}
type Plan struct {
	Format   string  `json:"format"`
	SourceID string  `json:"sourceId"`
	Entries  []Entry `json:"entries"`
}
type Item struct {
	LegacyID     int64  `json:"legacyId"`
	AttachmentID string `json:"attachmentId"`
	Status       string `json:"status"`
}
type Report struct {
	Format     string `json:"format"`
	PlanSHA256 string `json:"planSha256"`
	SourceID   string `json:"sourceId"`
	Status     string `json:"status"`
	Items      []Item `json:"items"`
}
type ledger struct {
	SourceID     string `gorm:"primaryKey"`
	LegacyID     int64  `gorm:"primaryKey"`
	EntrySHA256  string
	PlanSHA256   string
	AttachmentID string
	AppliedAt    time.Time
}

func (ledger) TableName() string { return "starter_attachment_imports" }

type sourceRow struct {
	ID             int64
	Name, Key, URL string
	DeletedAt      *time.Time
}

func (sourceRow) TableName() string { return "exa_file_upload_and_downloads" }

type prepared struct {
	entry    Entry
	data     []byte
	hash, id string
}

func parse(raw []byte) (Plan, error) {
	var p Plan
	if len(raw) > 1<<20 {
		return p, fmt.Errorf("plan exceeds 1 MiB")
	}
	if err := httpinput.Decode(raw, &p); err != nil {
		return p, err
	}
	if p.Format != Format || !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,99}$`).MatchString(p.SourceID) || len(p.Entries) < 1 || len(p.Entries) > 100 {
		return p, fmt.Errorf("invalid plan format, source or entry count")
	}
	seen := map[int64]bool{}
	keys := map[string]bool{}
	total := int64(0)
	for _, e := range p.Entries {
		if e.LegacyID < 1 || seen[e.LegacyID] || keys[e.Key] || !attachments.ValidName(e.Key) || !attachments.ValidName(e.Name) || !projects.ValidTenant(e.TenantID) || !attachments.ValidSubject(e.OwnerID) || e.SizeBytes < 1 || e.SizeBytes > attachments.MaxBytes || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(e.SHA256) {
			return p, fmt.Errorf("invalid or duplicate entry %d", e.LegacyID)
		}
		seen[e.LegacyID] = true
		keys[e.Key] = true
		total += e.SizeBytes
	}
	if total > MaxBatchBytes {
		return p, fmt.Errorf("batch exceeds 25 MiB")
	}
	return p, nil
}
func readPlan(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return nil, fmt.Errorf("plan must be a regular file of at most 1 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > 1<<20 {
		return nil, fmt.Errorf("plan exceeds 1 MiB")
	}
	return raw, nil
}
func entryHash(e Entry) string { raw, _ := json.Marshal(e); return attachments.Digest(raw) }
func targetID(source string, id int64) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("gva-starter-attachment/v1\x00%s\x00%d", source, id))).String()
}
func validateSource(ctx context.Context, db *gorm.DB, e Entry, lock bool) error {
	q := db.WithContext(ctx)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	var row sourceRow
	if err := q.Where("id = ? AND deleted_at IS NULL", e.LegacyID).Take(&row).Error; err != nil {
		return fmt.Errorf("legacy row %d unavailable", e.LegacyID)
	}
	if row.Key != e.Key {
		return fmt.Errorf("legacy key changed for %d", e.LegacyID)
	}
	// URL and legacy filename are deliberately not authority for path or ownership.
	principal := identity.WithPrincipal(ctx, identity.Principal{Subject: e.OwnerID})
	if _, err := access.NewGuard(db, access.CRUDSpec("attachments")).AuthorizeAll(principal, e.TenantID, []string{"attachments.read"}); err != nil {
		return fmt.Errorf("owner for %d needs an enabled account, membership and attachments.read", e.LegacyID)
	}

	return nil
}
func prepare(ctx context.Context, db *gorm.DB, p Plan, rootPath string) ([]prepared, error) {
	root, err := os.OpenRoot(rootPath)
	if err != nil {
		return nil, fmt.Errorf("source root unavailable")
	}
	defer root.Close()
	var rows []prepared
	for _, e := range p.Entries {
		if err = ctx.Err(); err != nil {
			return nil, err
		}
		if err = validateSource(ctx, db, e, false); err != nil {
			return nil, err
		}
		info, err := root.Lstat(e.Key)
		if err != nil || !info.Mode().IsRegular() || info.Size() != e.SizeBytes {
			return nil, fmt.Errorf("source %d must be a matching regular file (no symlinks)", e.LegacyID)
		}
		file, err := root.Open(e.Key)
		if err != nil {
			return nil, fmt.Errorf("source %d unavailable", e.LegacyID)
		}
		data, readErr := io.ReadAll(io.LimitReader(file, attachments.MaxBytes+1))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || int64(len(data)) != e.SizeBytes || attachments.Digest(data) != e.SHA256 {
			return nil, fmt.Errorf("content verification failed for %d", e.LegacyID)
		}
		rows = append(rows, prepared{entry: e, data: data, hash: entryHash(e), id: targetID(p.SourceID, e.LegacyID)})
	}
	return rows, nil
}
func existing(ctx context.Context, db *gorm.DB, source string, p prepared) (string, error) {
	var row ledger
	err := db.WithContext(ctx).Where("legacy_id = ?", p.entry.LegacyID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "ready", nil
	}
	if err != nil {
		return "", err
	}
	if row.SourceID != source || row.EntrySHA256 != p.hash || row.AttachmentID != p.id {
		return "", fmt.Errorf("legacy %d already has a different reviewed mapping", p.entry.LegacyID)
	}
	var target attachments.Record
	if err = db.WithContext(ctx).Where("id = ?", p.id).Take(&target).Error; err != nil {
		return "", fmt.Errorf("import target %d missing", p.entry.LegacyID)
	}
	e := p.entry
	if target.TenantID != e.TenantID || target.OwnerID != e.OwnerID || target.SizeBytes != e.SizeBytes || target.SHA256 != e.SHA256 {
		return "", fmt.Errorf("import target %d has drifted", e.LegacyID)
	}
	if target.DeletedAt != nil {
		return "already_deleted", nil
	}
	var blob attachments.Blob
	if err = db.WithContext(ctx).Where("attachment_id = ?", p.id).Take(&blob).Error; err != nil || int64(len(blob.Data)) != e.SizeBytes || attachments.Digest(blob.Data) != e.SHA256 {
		return "", fmt.Errorf("import target %d content unavailable", e.LegacyID)
	}
	return "already_imported", nil
}

// Run validates the immutable source snapshot before beginning any writes.
// Apply requires the exact raw plan SHA observed by the operator during check.
func Run(ctx context.Context, db *gorm.DB, planPath, rootPath, expectedSHA string, apply bool) (Report, error) {
	raw, err := readPlan(planPath)
	if err != nil {
		return Report{}, err
	}
	p, err := parse(raw)
	if err != nil {
		return Report{}, err
	}
	digest := attachments.Digest(raw)
	if apply && expectedSHA != digest {
		return Report{}, fmt.Errorf("apply requires the exact reviewed plan SHA-256")
	}
	rows, err := prepare(ctx, db, p, rootPath)
	if err != nil {
		return Report{}, err
	}
	report := Report{Format: "starter-attachment-import-report/v1", PlanSHA256: digest, SourceID: p.SourceID, Status: "checked", Items: []Item{}}
	run := func(tx *gorm.DB) error {
		if apply && tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(?)", int64(8264371306)).Error; err != nil {
				return err
			}
		}
		for _, row := range rows {
			status, err := existing(ctx, tx, p.SourceID, row)
			if err != nil {
				return err
			}
			if status == "ready" && apply {
				e := row.entry
				if err = validateSource(ctx, tx, e, true); err != nil {
					return err
				}
				now := time.Now().UTC()
				target := attachments.Record{ID: row.id, TenantID: e.TenantID, OwnerID: e.OwnerID, Name: e.Name, SizeBytes: e.SizeBytes, SHA256: e.SHA256, Version: 1, CreatedAt: now, UpdatedAt: now}
				if err = tx.Create(&target).Error; err != nil {
					return err
				}
				if err = tx.Create(&attachments.Blob{AttachmentID: row.id, Data: row.data}).Error; err != nil {
					return err
				}
				if err = tx.Create(&ledger{SourceID: p.SourceID, LegacyID: e.LegacyID, EntrySHA256: row.hash, PlanSHA256: digest, AttachmentID: row.id, AppliedAt: now}).Error; err != nil {
					return err
				}
				if err = attachments.Audit(tx, e.TenantID, "operator:starterctl", "attachment.import", row.id); err != nil {
					return err
				}
				status = "imported"
			}
			report.Items = append(report.Items, Item{LegacyID: row.entry.LegacyID, AttachmentID: row.id, Status: status})
		}
		return nil
	}
	if apply {
		err = db.WithContext(ctx).Transaction(run)
		report.Status = "applied"
	} else {
		err = run(db.WithContext(ctx))
	}
	if err != nil {
		return Report{}, err
	}
	return report, nil
}
