package workflow

import (
	"encoding/json"
	"time"

	"polar-thaw/internal/quality"
)

type Status string

const (
	StatusRegistered    Status = "registered"
	StatusRiskAssessed  Status = "risk_assessed"
	StatusPlanSubmitted Status = "plan_submitted"
	StatusPlanApproved  Status = "plan_approved"
	StatusReady         Status = "ready"
	StatusInProgress    Status = "in_progress"
	StatusPaused        Status = "paused"
	StatusCompleted     Status = "completed"
	StatusReleased      Status = "released"
	StatusRejected      Status = "rejected"
	StatusArchived      Status = "archived"
)

type IceCoreBatch struct {
	BatchID                   string                       `json:"batch_id"`
	CollectionSite            string                       `json:"collection_site"`
	CoreDepthM                float64                      `json:"core_depth_m"`
	CollectedAt               time.Time                    `json:"collected_at"`
	Custodian                 string                       `json:"custodian"`
	StorageTemperatureC       float64                      `json:"storage_temperature_c"`
	ContaminationBaseline     float64                      `json:"contamination_baseline_ppb"`
	BaselineFrozenAt          time.Time                    `json:"baseline_frozen_at"`
	CollectionID              string                       `json:"collection_id"`
	HandedOverAt              time.Time                    `json:"handed_over_at"`
	TemperatureReadings       []quality.TemperatureReading `json:"temperature_readings"`
	ContaminationBlankControl quality.BlankControl         `json:"contamination_blank_control"`
	BaselineVerification      quality.BaselineVerification `json:"baseline_verification"`
	FrozenBaselineDigest      string                       `json:"frozen_baseline_digest"`
	Status                    Status                       `json:"status"`
	Revision                  int64                        `json:"revision"`
	CreatedAt                 time.Time                    `json:"created_at"`
	Risk                      *quality.RiskResult          `json:"risk,omitempty"`
	RiskHistory               []RiskAssessmentRecord       `json:"risk_history"`
	Experiment                *ThawExperiment              `json:"experiment,omitempty"`
	Decision                  *ReviewDecision              `json:"decision,omitempty"`
	ReviewPreflight           *ReviewPreflight             `json:"review_preflight,omitempty"`
}

type RiskAssessmentRecord struct {
	Sequence   int                `json:"sequence"`
	AssessedAt time.Time          `json:"assessed_at"`
	Input      quality.RiskInput  `json:"input"`
	Result     quality.RiskResult `json:"result"`
	Reason     string             `json:"reason"`
	AssessorID string             `json:"assessor_id"`
}

type ThawExperiment struct {
	ExperimentID             string                  `json:"experiment_id"`
	BatchID                  string                  `json:"batch_id"`
	Plan                     quality.PlanInput       `json:"plan"`
	PlanAssessment           quality.PlanAssessment  `json:"plan_assessment"`
	PlanDecision             *PlanDecision           `json:"plan_decision,omitempty"`
	PlanRevisions            []PlanRevision          `json:"plan_revisions"`
	CurrentPlanRevision      int                     `json:"current_plan_revision"`
	PendingPlanItems         []PendingPlanItem       `json:"pending_plan_items"`
	ReadinessGate            *quality.GateResult     `json:"readiness_gate,omitempty"`
	ReadinessAttempts        []ReadinessAttempt      `json:"readiness_attempts"`
	CurrentReadinessEvidence *quality.ReadinessInput `json:"current_readiness_evidence,omitempty"`
	Observations             []Observation           `json:"observations"`
	Anomalies                []Anomaly               `json:"anomalies"`
	CorrectiveActions        []CorrectiveAction      `json:"corrective_actions"`
	ExecutionSummary         ExecutionSummary        `json:"execution_summary"`
	AnomalySummary           AnomalySummary          `json:"anomaly_summary"`
	Status                   Status                  `json:"status"`
	Revision                 int64                   `json:"revision"`
}

type PendingPlanItem struct {
	ItemID      string `json:"item_id"`
	Description string `json:"description"`
	Required    bool   `json:"required"`
}

type PlanItemResolution struct {
	ItemID      string `json:"item_id"`
	Disposition string `json:"disposition"`
}

type PlanRevision struct {
	Revision          int                    `json:"revision"`
	Plan              quality.PlanInput      `json:"plan"`
	Assessment        quality.PlanAssessment `json:"assessment"`
	SubmittedBy       string                 `json:"submitted_by"`
	SubmittedAt       time.Time              `json:"submitted_at"`
	DifferenceSummary []string               `json:"difference_summary"`
	ItemResolutions   []PlanItemResolution   `json:"item_resolutions,omitempty"`
	Decision          *PlanDecision          `json:"decision,omitempty"`
}

type ReadinessAttempt struct {
	Attempt         int                    `json:"attempt"`
	PreviousAttempt int                    `json:"previous_attempt,omitempty"`
	Evidence        quality.ReadinessInput `json:"evidence"`
	Result          quality.GateResult     `json:"result"`
	CheckedAt       time.Time              `json:"checked_at"`
}

type ExecutionSummary struct {
	ObservationCount           int     `json:"observation_count"`
	MaximumSamplingIntervalMin int     `json:"maximum_sampling_interval_minutes"`
	TemperaturePeakC           float64 `json:"temperature_peak_c"`
	ContaminationPeakPPB       float64 `json:"contamination_peak_ppb"`
	CumulativeAliquotVolumeML  float64 `json:"cumulative_aliquot_volume_ml"`
	AvailableVolumeML          float64 `json:"available_volume_ml"`
	ProcessLossML              float64 `json:"process_loss_ml"`
	UnexplainedLossML          float64 `json:"unexplained_loss_ml"`
}

type AnomalySummary struct {
	OpenCount              int      `json:"open_count"`
	IsolatedAliquotIDs     []string `json:"isolated_aliquot_ids"`
	RejectInterlockReasons []string `json:"reject_interlock_reasons"`
}

type PlanDecision struct {
	Decision     string            `json:"decision"`
	ReviewerID   string            `json:"reviewer_id"`
	Notes        string            `json:"notes"`
	Restrictions []string          `json:"restrictions"`
	DecidedAt    time.Time         `json:"decided_at"`
	PlanRevision int               `json:"plan_revision"`
	PendingItems []PendingPlanItem `json:"pending_items,omitempty"`
}

type Observation struct {
	ObservationID     string                         `json:"observation_id"`
	Step              string                         `json:"step"`
	RecordedAt        time.Time                      `json:"recorded_at"`
	ElapsedMinutes    int                            `json:"elapsed_minutes"`
	TemperatureC      float64                        `json:"temperature_c"`
	ContaminationPPB  float64                        `json:"contamination_ppb"`
	Aliquots          []Aliquot                      `json:"aliquots"`
	Notes             string                         `json:"notes"`
	Final             bool                           `json:"final"`
	StepSequence      int                            `json:"step_sequence"`
	AvailableVolumeML float64                        `json:"available_volume_ml"`
	ProcessLossML     float64                        `json:"process_loss_ml"`
	Assessment        *quality.ObservationAssessment `json:"assessment,omitempty"`
}

type Aliquot struct {
	AliquotID string  `json:"aliquot_id"`
	VolumeML  float64 `json:"volume_ml"`
	Container string  `json:"container"`
}

type Anomaly struct {
	AnomalyID          string                    `json:"anomaly_id"`
	Input              quality.AnomalyInput      `json:"input"`
	Assessment         quality.AnomalyAssessment `json:"assessment"`
	ReportedBy         string                    `json:"reported_by"`
	ReportedAt         time.Time                 `json:"reported_at"`
	Resolved           bool                      `json:"resolved"`
	AffectedAliquotIDs []string                  `json:"affected_aliquot_ids"`
	IsolatedAliquotIDs []string                  `json:"isolated_aliquot_ids"`
}

type CorrectiveAction struct {
	ActionID  string                        `json:"action_id"`
	AnomalyID string                        `json:"anomaly_id"`
	Input     quality.CorrectiveActionInput `json:"input"`
	Result    quality.CorrectionResult      `json:"result"`
	CreatedAt time.Time                     `json:"created_at"`
}

type ReviewDecision struct {
	Decision        string    `json:"decision"`
	ReviewerID      string    `json:"reviewer_id"`
	Opinion         string    `json:"opinion"`
	Signature       string    `json:"signature"`
	DecidedAt       time.Time `json:"decided_at"`
	ArchiveDigest   string    `json:"archive_digest,omitempty"`
	PreflightDigest string    `json:"preflight_digest"`
	BasisRevision   int64     `json:"basis_revision"`
	BasisChainHead  string    `json:"basis_chain_head"`
	Reasons         []string  `json:"reasons"`
}

type PreflightItem struct {
	Code   string `json:"code"`
	Passed bool   `json:"passed"`
	Detail string `json:"detail"`
}

type ReviewPreflight struct {
	BatchRevision   int64           `json:"batch_revision"`
	ChainHead       string          `json:"chain_head"`
	ChecklistDigest string          `json:"checklist_digest"`
	Items           []PreflightItem `json:"items"`
	BlockingItems   []string        `json:"blocking_items"`
}

type CommandResponse struct {
	BatchID          string          `json:"batch_id"`
	PreviousStatus   Status          `json:"previous_status,omitempty"`
	Status           Status          `json:"status"`
	Revision         int64           `json:"revision"`
	Event            string          `json:"event"`
	EvidenceDigest   string          `json:"evidence_digest,omitempty"`
	Result           json.RawMessage `json:"result,omitempty"`
	IdempotentReplay bool            `json:"idempotent_replay,omitempty"`
}
