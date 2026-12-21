package tunnel

import (
	"context"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpencoding"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
)

type cancelReader struct {
	ctx    context.Context
	reader io.Reader
}

func (r *cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.reader.Read(p)
}

// The only download is the one immutable constructor-approved artifact. Caller
// input selects an authorized agent resource, never a path, URL or release.
func (m *Module) serveAgentArtifact(w http.ResponseWriter, r *http.Request, tenant, id string) error {
	d, err := permission(r.Context(), m.service.db, tenant, "agents", "artifact")
	if err != nil {
		return err
	}
	var agent Agent
	if err = scopedResource(m.service.db.WithContext(r.Context()), d, "agents").Where("id = ?", id).Take(&agent).Error; err != nil {
		return notFound(err)
	}
	if err = m.service.checkCatalog(r.Context(), m.service.db); err != nil {
		return err
	}
	if m.options.AgentBundle == nil {
		return agentartifact.ErrArtifact
	}
	if r.Header.Get("Range") != "" || r.URL.RawQuery != "" {
		return ErrInvalid
	}
	select {
	case m.downloads <- struct{}{}:
	default:
		return ErrCapacity
	}
	defer func() { <-m.downloads }()
	ctx, finish, err := m.begin(r.Context())
	if err != nil {
		return err
	}
	defer finish()
	check, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	guard, err := socketGuard(check, r, false)
	if err != nil {
		return err
	}
	defer guard()
	descriptor := m.options.AgentBundle.Descriptor()
	reader, size := m.options.AgentBundle.Open(), descriptor.Size
	compressed, compressedSize := m.options.AgentBundle.Gzip()
	w.Header().Add("Vary", "Accept-Encoding")
	encoded, acceptable := httpencoding.SelectGzip(r.Header, compressed != nil)
	if !acceptable {
		noStore(w)
		w.WriteHeader(http.StatusNotAcceptable)
		return nil
	}
	if encoded {
		reader, size = compressed, compressedSize
		w.Header().Set("Content-Encoding", "gzip")
	}
	noStore(w)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="starteredge"`)
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	w.Header().Set("X-Starter-Artifact-SHA256", descriptor.SHA256)
	_, err = io.Copy(w, &cancelReader{ctx: check, reader: reader})
	return err
}
