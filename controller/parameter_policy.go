package controller

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/relayparam"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func parameterPolicyError(c *gin.Context, err error) {
	if errors.Is(err, model.ErrParameterPolicyConflict) {
		common.ApiErrorStatus(c, http.StatusConflict, common.NewMessage("Changes were not saved. Reload if another administrator changed this configuration."))
		return
	}
	common.ApiErrorStatus(c, http.StatusBadRequest, common.NewMessage("Invalid parameters"))
}

// Reject ambiguous input before decoding a revision or its embedded request.
// In particular the simulator must never receive dashboard credentials.
func readParameterPolicyInput(c *gin.Context, dst any) bool {
	raw, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20))
	if err != nil || relayparam.ValidateSupportOnlyPolicyConfigJSON(raw, dst) != nil || common.Unmarshal(raw, dst) != nil {
		parameterPolicyError(c, nil)
		return false
	}
	return true
}

func InspectParameterPolicy(c *gin.Context) {
	userID, err := strconv.Atoi(c.DefaultQuery("user_id", "0"))
	if err != nil || userID < 0 {
		parameterPolicyError(c, nil)
		return
	}
	sources, err := model.InspectParameterPolicySources(c.Query("model"), userID)
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	report, err := service.AnalyzeParameterPolicyMigration(sources)
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	common.ApiSuccess(c, report)
}

func SimulateParameterPolicy(c *gin.Context) {
	var input service.ParameterPolicySimulation
	if !readParameterPolicyInput(c, &input) {
		return
	}
	sources, err := model.InspectParameterPolicySources(input.Draft.Model.Model, input.Draft.UserID)
	if err == nil {
		err = service.ValidateParameterPolicyDraft(sources, &input.Draft)
	}
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	groups, err := service.SimulateParameterPolicy(c.Request.Context(), &input, sources, middleware.ValidatePolicyRequest)
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	common.ApiSuccess(c, gin.H{"groups": groups})
}

func PublishParameterPolicy(c *gin.Context) {
	var request struct {
		Draft            model.ParameterPolicyRelease `json:"draft"`
		ExpectedRevision string                       `json:"expected_revision"`
		Reviewed         bool                         `json:"reviewed"`
		BackupVerified   bool                         `json:"backup_verified"`
		NodesReady       bool                         `json:"nodes_ready"`
	}
	if !readParameterPolicyInput(c, &request) {
		return
	}
	if !request.BackupVerified || !request.NodesReady {
		parameterPolicyError(c, nil)
		return
	}
	draft := request.Draft
	sources, err := model.InspectParameterPolicySources(draft.Model.Model, draft.UserID)
	if err == nil {
		err = service.ValidateParameterPolicyDraft(sources, &draft)
	}
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	report, err := service.AnalyzeParameterPolicyMigration(sources)
	if err != nil || report.Risk == "red" {
		parameterPolicyError(c, err)
		return
	}
	// Only the exact, automatically generated green proposal is eligible
	// without explicit review. A client cannot attest to its own risk level.
	if !request.Reviewed {
		proposed, proposalErr := common.Marshal(report.Draft)
		submitted, draftErr := common.Marshal(draft)
		if report.Risk != "green" || report.Active != nil && report.Active.SourceDigest != sources.SourceDigest ||
			proposalErr != nil || draftErr != nil || !bytes.Equal(proposed, submitted) {
			parameterPolicyError(c, nil)
			return
		}
	}
	// Recheck the V1 sources, reachable set and current pointer under the
	// database lock. A browser preview never authorizes a stale update.
	published, err := model.PublishParameterPolicy(draft, request.ExpectedRevision)
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	recordManageAudit(c, "model.parameter_policy.publish", map[string]any{"model": draft.Model.Model, "scope_user_id": draft.UserID, "revision": published.Revision, "previous": request.ExpectedRevision, "risk": report.Risk, "reviewed": request.Reviewed, "backup_verified": request.BackupVerified, "nodes_ready": request.NodesReady})
	common.ApiSuccess(c, gin.H{"revision": published.Revision})
}

func RollbackParameterPolicy(c *gin.Context) {
	var request struct {
		Model            string `json:"model"`
		UserID           int    `json:"user_id"`
		ExpectedRevision string `json:"expected_revision"`
	}
	if !readParameterPolicyInput(c, &request) {
		return
	}
	revision, err := model.RollbackParameterPolicy(request.Model, request.UserID, request.ExpectedRevision)
	if err != nil {
		parameterPolicyError(c, err)
		return
	}
	recordManageAudit(c, "model.parameter_policy.rollback", map[string]any{"model": request.Model, "scope_user_id": request.UserID, "revision": revision, "previous": request.ExpectedRevision})
	common.ApiSuccess(c, gin.H{"revision": revision})
}
