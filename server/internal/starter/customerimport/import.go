// Package customerimport is offline-only explicit legacy customer backfill.
package customerimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"io"
	"os"
	"regexp"
	"time"
)

const Format = "starter-customer-import/v1"

type Entry struct {
	LegacyID     int64  `json:"legacyId"`
	SourceSHA256 string `json:"sourceSha256"`
	TenantID     string `json:"tenantId"`
	OwnerID      string `json:"ownerId"`
}
type Plan struct {
	Format   string  `json:"format"`
	SourceID string  `json:"sourceId"`
	Entries  []Entry `json:"entries"`
}
type Item struct {
	LegacyID   int64  `json:"legacyId"`
	CustomerID string `json:"customerId"`
	Status     string `json:"status"`
}
type Report struct {
	Format     string `json:"format"`
	PlanSHA256 string `json:"planSha256"`
	SourceID   string `json:"sourceId"`
	Status     string `json:"status"`
	Items      []Item `json:"items"`
}
type ScanItem struct {
	LegacyID     int64   `json:"legacyId"`
	SourceSHA256 string  `json:"sourceSha256,omitempty"`
	LegacyUserID *uint64 `json:"legacyUserId"`
	LegacyRoleID *uint64 `json:"legacyRoleId"`
	Valid        bool    `json:"valid"`
}
type ScanReport struct {
	Format string     `json:"format"`
	NextID int64      `json:"nextId"`
	Items  []ScanItem `json:"items"`
}
type sourceRow struct {
	ID                 int64      `json:"id"`
	CustomerName       *string    `json:"name"`
	CustomerPhoneData  *string    `json:"phone"`
	SysUserID          *uint64    `json:"legacyUserId"`
	SysUserAuthorityID *uint64    `json:"legacyRoleId"`
	CreatedAt          *time.Time `json:"createdAt"`
	UpdatedAt          *time.Time `json:"updatedAt"`
}

func (sourceRow) TableName() string { return "exa_customers" }

type ledger struct {
	LegacyID    int64 `gorm:"primaryKey"`
	SourceID    string
	EntrySHA256 string
	PlanSHA256  string
	CustomerID  string
	AppliedAt   time.Time
}

func (ledger) TableName() string { return "starter_customer_imports" }
func digest(raw []byte) string   { sum := sha256.Sum256(raw); return hex.EncodeToString(sum[:]) }
func data(row sourceRow) (string, string) {
	name, phone := "", ""
	if row.CustomerName != nil {
		name = *row.CustomerName
	}
	if row.CustomerPhoneData != nil {
		phone = *row.CustomerPhoneData
	}
	return name, phone
}
func sourceSHA(row sourceRow) (string, error) {
	if row.CreatedAt != nil {
		v := row.CreatedAt.UTC()
		row.CreatedAt = &v
	}
	if row.UpdatedAt != nil {
		v := row.UpdatedAt.UTC()
		row.UpdatedAt = &v
	}
	raw, err := json.Marshal(row)
	if err != nil {
		return "", fmt.Errorf("invalid source timestamp")
	}
	return digest(raw), nil
}
func sourceQuery(db *gorm.DB) *gorm.DB {
	// Fetch at most one character beyond each business bound, rather than loading
	// arbitrarily large legacy text. Invalid rows are reported, never truncated in.
	return db.Table("exa_customers").Select("id, SUBSTR(customer_name,1,201) AS customer_name, SUBSTR(customer_phone_data,1,65) AS customer_phone_data, sys_user_id, sys_user_authority_id, created_at, updated_at").Where("deleted_at IS NULL")
}
func Scan(ctx context.Context, db *gorm.DB, afterID int64, limit int) (ScanReport, error) {
	if db == nil || afterID < 0 || limit < 1 || limit > 100 {
		return ScanReport{}, fmt.Errorf("invalid scan range")
	}
	db = db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(ctx)
	var rows []sourceRow
	if err := sourceQuery(db).Where("id>?", afterID).Order("id").Limit(limit).Find(&rows).Error; err != nil {
		return ScanReport{}, fmt.Errorf("legacy customer scan unavailable")
	}
	report := ScanReport{Format: "starter-customer-scan/v1", NextID: afterID, Items: []ScanItem{}}
	for _, row := range rows {
		name, phone := data(row)
		valid := customers.ValidData(name, phone)
		hash := ""
		if valid {
			var hashErr error
			hash, hashErr = sourceSHA(row)
			valid = hashErr == nil
		}
		report.Items = append(report.Items, ScanItem{LegacyID: row.ID, SourceSHA256: hash, LegacyUserID: row.SysUserID, LegacyRoleID: row.SysUserAuthorityID, Valid: valid})
		report.NextID = row.ID
	}
	return report, nil
}
func parse(raw []byte) (Plan, error) {
	var p Plan
	if len(raw) > 1<<20 || httpinput.Decode(raw, &p) != nil {
		return p, fmt.Errorf("invalid customer import plan")
	}
	if p.Format != Format || !regexp.MustCompile(`^[a-z][a-z0-9_-]{0,99}$`).MatchString(p.SourceID) || len(p.Entries) < 1 || len(p.Entries) > 100 {
		return p, fmt.Errorf("invalid customer import format/source/count")
	}
	// Require exact field spelling, including nested entry keys.
	var shape struct {
		Format   json.RawMessage              `json:"format"`
		SourceID json.RawMessage              `json:"sourceId"`
		Entries  []map[string]json.RawMessage `json:"entries"`
	}
	if json.Unmarshal(raw, &shape) != nil {
		return p, fmt.Errorf("invalid plan shape")
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	for key := range fields {
		if key != "format" && key != "sourceId" && key != "entries" {
			return p, fmt.Errorf("invalid plan field")
		}
	}
	seen := map[int64]bool{}
	for i, e := range p.Entries {
		if e.LegacyID < 1 || seen[e.LegacyID] || !regexp.MustCompile(`^[a-f0-9]{64}$`).MatchString(e.SourceSHA256) || !projects.ValidTenant(e.TenantID) || !customers.ValidSubject(e.OwnerID) {
			return p, fmt.Errorf("invalid or duplicate customer mapping")
		}
		seen[e.LegacyID] = true
		for key := range shape.Entries[i] {
			if key != "legacyId" && key != "sourceSha256" && key != "tenantId" && key != "ownerId" {
				return p, fmt.Errorf("invalid mapping field")
			}
		}
	}
	return p, nil
}
func readPlan(path string) (Plan, string, error) {
	var p Plan
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return p, "", fmt.Errorf("plan must be a regular file of at most 1 MiB")
	}
	file, err := os.Open(path)
	if err != nil {
		return p, "", fmt.Errorf("plan unavailable")
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err != nil {
		return p, "", fmt.Errorf("plan unavailable")
	}
	p, err = parse(raw)
	return p, digest(raw), err
}
func entrySHA(e Entry) string { raw, _ := json.Marshal(e); return digest(raw) }
func targetID(source string, id int64) string {
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(fmt.Sprintf("gva-starter-customer/v1\x00%s\x00%d", source, id))).String()
}
func sourceFor(ctx context.Context, db *gorm.DB, e Entry, lock bool) (sourceRow, error) {
	var row sourceRow
	q := sourceQuery(db.WithContext(ctx)).Where("id=?", e.LegacyID)
	if lock {
		q = q.Clauses(clause.Locking{Strength: "SHARE"})
	}
	if err := q.Take(&row).Error; err != nil {
		return row, fmt.Errorf("legacy customer %d unavailable", e.LegacyID)
	}
	name, phone := data(row)
	hash, hashErr := sourceSHA(row)
	if !customers.ValidData(name, phone) || hashErr != nil || hash != e.SourceSHA256 {
		return row, fmt.Errorf("legacy customer %d content changed or invalid", e.LegacyID)
	}
	if err := customers.ValidateOwner(ctx, db, e.TenantID, e.OwnerID); err != nil {
		return row, fmt.Errorf("customer %d target owner requires an existing enabled account and read membership", e.LegacyID)
	}
	return row, nil
}
func existing(ctx context.Context, db *gorm.DB, p Plan, e Entry) (string, error) {
	var proof ledger
	err := db.WithContext(ctx).Where("legacy_id=?", e.LegacyID).Take(&proof).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "ready", nil
	}
	if err != nil {
		return "", fmt.Errorf("customer import ledger unavailable")
	}
	id := targetID(p.SourceID, e.LegacyID)
	if proof.SourceID != p.SourceID || proof.EntrySHA256 != entrySHA(e) || proof.CustomerID != id {
		return "", fmt.Errorf("legacy customer %d already has a different reviewed mapping", e.LegacyID)
	}
	var target customers.Record
	if err = db.WithContext(ctx).Where("id=?", id).Take(&target).Error; err != nil {
		return "", fmt.Errorf("customer import target %d missing", e.LegacyID)
	}
	if target.TenantID != e.TenantID || target.OwnerID != e.OwnerID {
		return "", fmt.Errorf("customer import target %d scope changed", e.LegacyID)
	}
	if target.DeletedAt != nil {
		return "already_deleted", nil
	}
	return "already_imported", nil
}
func Run(ctx context.Context, db *gorm.DB, path, expectedSHA string, apply bool) (Report, error) {
	if db == nil {
		return Report{}, fmt.Errorf("customer database unavailable")
	}
	p, planSHA, err := readPlan(path)
	if err != nil {
		return Report{}, err
	}
	if apply && expectedSHA != planSHA {
		return Report{}, fmt.Errorf("apply requires the exact reviewed plan SHA-256")
	}
	db = db.WithContext(ctx).Session(&gorm.Session{Logger: logger.Discard})
	// Validate all reviewed source values before any mutation; repeat under locks.
	for _, e := range p.Entries {
		if _, err = sourceFor(ctx, db, e, false); err != nil {
			return Report{}, err
		}
	}
	report := Report{Format: "starter-customer-import-report/v1", PlanSHA256: planSHA, SourceID: p.SourceID, Status: "checked", Items: []Item{}}
	run := func(tx *gorm.DB) error {
		if apply && tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(8264371308)").Error; err != nil {
				return err
			}
		}
		for _, e := range p.Entries {
			status, err := existing(ctx, tx, p, e)
			if err != nil {
				return err
			}
			id := targetID(p.SourceID, e.LegacyID)
			if status == "ready" && apply {
				source, err := sourceFor(ctx, tx, e, true)
				if err != nil {
					return err
				}
				name, phone := data(source)
				now := time.Now().UTC()
				if err = tx.Create(&customers.Record{ID: id, TenantID: e.TenantID, OwnerID: e.OwnerID, Name: name, Phone: phone, Version: 1, CreatedAt: now, UpdatedAt: now}).Error; err != nil {
					return fmt.Errorf("customer import write failed")
				}
				if err = tx.Create(&ledger{LegacyID: e.LegacyID, SourceID: p.SourceID, EntrySHA256: entrySHA(e), PlanSHA256: planSHA, CustomerID: id, AppliedAt: now}).Error; err != nil {
					return fmt.Errorf("customer import ledger write failed")
				}
				if err = customers.Audit(tx, e.TenantID, "operator:starterctl", "customer.import", id); err != nil {
					return fmt.Errorf("customer import audit unavailable")
				}
				status = "imported"
			}
			report.Items = append(report.Items, Item{LegacyID: e.LegacyID, CustomerID: id, Status: status})
		}
		return nil
	}
	if apply {
		err = db.Transaction(run)
		report.Status = "applied"
	} else {
		err = run(db)
	}
	if err != nil {
		return Report{}, err
	}
	return report, nil
}
