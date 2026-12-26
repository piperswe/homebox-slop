package garage

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestComponentProvenancePreservesFactoryOriginOnRefit(t *testing.T) {
	part, originalHost, otherHost := uuid.New(), uuid.New(), uuid.New()
	origin := ComponentProvenance{Origin: OriginFactory, OriginalHostID: originalHost, Source: "Original build sheet", Confidence: "confirmed"}
	require.NoError(t, origin.Validate(part))
	timeline := []Installation{{ID: uuid.New(), PartID: part, HostID: originalHost, Start: mountPoint("01", "", 1), Revision: 1}}
	transfer, err := PlanInstallationBatch(timeline, []InstallationAction{{Kind: TransferPart, InstallationID: timeline[0].ID,
		NewID: uuid.New(), PartID: part, HostID: otherHost, ExpectedRevision: 1, At: mountPoint("03", "", 1)}}, installationToday)
	require.NoError(t, err)
	require.Equal(t, otherHost, transfer[1].After.HostID)
	require.Equal(t, originalHost, origin.OriginalHostID)
	origin.Origin = OriginReplacement
	require.ErrorIs(t, origin.Validate(part), ErrInstallationInput)
}

func TestCompatibilityRequiresEvidenceForPublishedOrConditionalFit(t *testing.T) {
	evidence := CompatibilityEvidence{PartID: uuid.New(), HostID: uuid.New(), PositionID: uuid.New(),
		Source: "published", State: FitConditional}
	require.ErrorIs(t, evidence.Validate(), ErrInstallationInput)
	evidence.Reference = "Fork installation instructions"
	require.ErrorIs(t, evidence.Validate(), ErrInstallationInput)
	evidence.Constraints = "Requires tapered steerer adapter"
	require.NoError(t, evidence.Validate())
}
