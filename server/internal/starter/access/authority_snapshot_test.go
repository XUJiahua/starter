package access

import (
	"fmt"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
)

func BenchmarkAuthoritySnapshot(b *testing.B) {
	for _, roles := range []int{1, 32, 128} {
		b.Run(fmt.Sprintf("roles_%d", roles), func(b *testing.B) {
			rows := make([]identitystore.PermissionRow, 0, roles*5)
			keys := []string{"tunnel.agents.verify", "tunnel.agents.read", "tunnel.sites.read", "tunnel.applications.read", "tunnel.applications.probe"}
			for r := range roles {
				for _, key := range keys {
					rows = append(rows, identitystore.PermissionRow{Live: 1, AccountID: "11111111-1111-4111-8111-111111111111", AccountVersion: 1, PlatformAssignmentVersion: 1, TenantID: "alpha", TenantVersion: 1, MemberID: "22222222-2222-4222-8222-222222222222", MemberVersion: 1, AssignmentVersion: 1, RoleID: fmt.Sprintf("%036d", r+1), RoleVersion: 1, PermissionKey: key, DataRange: "own"})
				}
			}
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				if _, err := snapshotAuthority(rows, keys); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
