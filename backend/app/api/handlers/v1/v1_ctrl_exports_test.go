package v1

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/sysadminsmedia/homebox/backend/internal/data/repo"
)

func TestActiveCollectionJobDeletionGuard(t *testing.T) {
	for _, tc := range []struct {
		name    string
		kind    string
		status  string
		blocked bool
	}{
		{name: "pending export", kind: "export", status: "pending", blocked: true},
		{name: "running export", kind: "export", status: "running", blocked: true},
		{name: "completed export", kind: "export", status: "completed", blocked: false},
		{name: "failed export", kind: "export", status: "failed", blocked: false},
		{name: "running import", kind: "import", status: "running", blocked: true},
		{name: "pending import", kind: "import", status: "pending", blocked: true},
		{name: "failed import", kind: "import", status: "failed", blocked: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.blocked, isActiveCollectionJob(repo.ExportOut{
				Kind: tc.kind, Status: tc.status,
			}))
		})
	}
}
