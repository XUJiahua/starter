package main

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"gorm.io/gorm"
)

func entryCatalogue(ctx context.Context, db *gorm.DB, path, sha string, apply, ack bool) (tunnel.EntryPlan, error) {
	file, e := os.Open(path)
	if e != nil {
		return tunnel.EntryPlan{}, fmt.Errorf("entry catalogue unavailable")
	}
	defer file.Close()
	st, e := file.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Size() > 65536 {
		return tunnel.EntryPlan{}, fmt.Errorf("invalid entry catalogue file")
	}
	raw, e := io.ReadAll(io.LimitReader(file, 65537))
	if e != nil || len(raw) > 65536 {
		return tunnel.EntryPlan{}, fmt.Errorf("invalid entry catalogue size")
	}
	var input tunnel.EntryCatalog
	if httpinput.Decode(raw, &input) != nil {
		return tunnel.EntryPlan{}, fmt.Errorf("invalid entry catalogue")
	}
	if apply {
		return tunnel.ApplyEntries(ctx, db, input, sha, ack)
	}
	return tunnel.PlanEntries(ctx, db, input)
}
