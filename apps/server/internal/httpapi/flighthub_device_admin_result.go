package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"aerosight/server/internal/database"
	"aerosight/server/internal/database/sqlcgen"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

var errFHDeviceAdminResultConflict = errors.New("device admin result cannot be confirmed")

func (s *Server) fhConfirmDeviceAdminResult(c *gin.Context) {
	pid, projectErr := projectID(c)
	cid, connectorErr := connectorID(c)
	jobID, jobErr := uuid.Parse(c.Param("jobId"))
	if projectErr != nil || connectorErr != nil || jobErr != nil {
		fhActionFailure(c, errFHInput)
		return
	}

	var input struct {
		Outcome string `json:"outcome"`
		Note    string `json:"note"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 8192)
	if err := c.ShouldBindJSON(&input); err != nil {
		fhActionFailure(c, errFHInput)
		return
	}
	input.Note = strings.TrimSpace(input.Note)
	if (input.Outcome != "succeeded" && input.Outcome != "failed") || input.Note == "" || utf8.RuneCountInString(input.Note) > 500 || strings.ContainsRune(input.Note, 0) {
		fhActionFailure(c, errFHInput)
		return
	}

	ctx := c.Request.Context()
	uid := currentUser(c).ID
	const permission = "device:configure"
	access, err := s.projectAccess(ctx, s.queries, uid, pid, permission)
	if err != nil {
		fhActionFailure(c, err)
		return
	}
	audit := database.AuditContext{
		ProjectID: pid, TeamID: access.TeamID, ActorUserID: uid, RequestID: c.GetHeader("X-Request-ID"),
		Action: "connector.device-admin.confirm", ResourceType: "connector_device_admin_job", ResourceID: jobID.String(),
		Input: input, PolicyResult: map[string]any{"permission": permission, "role": "owner-or-admin"},
	}
	result, err := database.AuditedWrite(ctx, s.db, audit, s.authorizeWrite(uid, pid, access.TeamID, permission, true), func(w *database.WriteTx) (gin.H, error) {
		count, err := w.Queries.FHDeviceAdminConfirm(ctx, sqlcgen.FHDeviceAdminConfirmParams{
			ID: jobID, ProjectID: pid, TeamID: access.TeamID, ConnectorInstanceID: cid,
			Outcome: input.Outcome, Note: input.Note, ActorUserID: uid,
		})
		if err != nil {
			return nil, err
		}
		if count != 1 {
			return nil, errFHDeviceAdminResultConflict
		}
		return gin.H{"id": jobID.String(), "status": input.Outcome}, nil
	})
	if errors.Is(err, errFHDeviceAdminResultConflict) {
		c.JSON(http.StatusConflict, gin.H{"error": gin.H{"code": "device_admin_result_not_confirmable"}})
		return
	}
	if err != nil {
		fhActionFailure(c, err)
		return
	}
	c.JSON(http.StatusOK, result)
}
