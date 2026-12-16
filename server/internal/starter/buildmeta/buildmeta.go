// Package buildmeta exposes only bounded, immutable artifact identity in explicit previews.
package buildmeta

import (
	"encoding/hex"
	"fmt"
	"net/http"
	"regexp"

	"github.com/gin-gonic/gin"
)

var BuildID, SourceHash, Revision, AssetManifestHash string

// SharedExampleHash binds the reviewed example built alongside this controller.
// A controller built without the release linker flags cannot enable sharing.
var SharedExampleHash string

var uuid = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func digest(v string, size int) bool {
	b, err := hex.DecodeString(v)
	return err == nil && len(b) == size
}

// Register is disabled by default. A malformed explicit preview fails startup.
func Register(router *gin.Engine, instance string) error {
	if instance == "" {
		return nil
	}
	if !uuid.MatchString(instance) || !uuid.MatchString(BuildID) || !digest(SourceHash, 32) || !digest(Revision, 20) || !digest(AssetManifestHash, 32) {
		return fmt.Errorf("preview requires valid instance and immutable build identity")
	}
	router.GET("/__starter/preview", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		c.JSON(http.StatusOK, gin.H{"instanceId": instance, "buildId": BuildID, "sourceHash": SourceHash, "revision": Revision, "assetManifestHash": AssetManifestHash})
	})
	return nil
}
