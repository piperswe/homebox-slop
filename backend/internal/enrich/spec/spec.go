// Package spec holds the enrichment vocabulary that both the data layer and
// the enrichment engine need: stage names now, and later the stage graph,
// states, outcomes, decisions, changes, evidence and question kinds.
//
// It imports nothing from repo or enrich, so both can import it.
package spec

// Stage names one step of the fixed enrichment graph.
type Stage string

// The ten stages, named as they are stored and as members see them.
const (
	StageIdentify  Stage = "identify"
	StageRecord    Stage = "record"
	StageDocuments Stage = "documents"
	StageDrivers   Stage = "drivers"
	StagePurchase  Stage = "purchase"
	StageWarranty  Stage = "warranty"
	StageValue     Stage = "value"
	StageCable     Stage = "cable"
	StageGarage    Stage = "garage"
	StageVerify    Stage = "verify"
)

// Stages returns every stage in graph order.
func Stages() []Stage {
	return []Stage{
		StageIdentify, StageRecord, StageDocuments, StageDrivers, StagePurchase,
		StageWarranty, StageValue, StageCable, StageGarage, StageVerify,
	}
}
