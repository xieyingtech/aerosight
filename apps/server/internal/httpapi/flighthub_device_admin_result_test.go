package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"

	"aerosight/server/internal/database/sqlcgen"

	"github.com/google/uuid"
)

func TestFlightHubDeviceAdminResultLifecycle(t *testing.T) {
	f := newAPIFixture(t)
	team, project := f.project(t)
	connector, device := f.device(t, team, project)
	_, otherProject := f.project(t)
	var operator int
	if err := f.db.QueryRow("select id from users where email='admin@example.com'").Scan(&operator); err != nil {
		t.Fatal(err)
	}
	approval := uuid.New()
	_, err := f.db.Exec(`insert into approval_requests(id,project_id,team_id,resource_type,resource_id,action,requested_by_user_id,expires_at)
		values($1,$2,$3,'device',$4,'flighthub.admin.rtk-calibrate',$5,now()-interval '1 hour')`,
		approval, project, team, fmt.Sprint(device), operator)
	if err != nil {
		t.Fatal(err)
	}

	insertJob := func(action, capability, flag, status string, ageMinutes int) uuid.UUID {
		t.Helper()
		id := uuid.New()
		_, err := f.db.Exec(`insert into connector_jobs(job_type,id,project_id,team_id,connector_instance_id,device_id,
			requested_by_user_id,approval_request_id,action_kind,capability_code,feature_flag,idempotency_key,request_digest,
			request_envelope_json,status,attempt_count,result_json,updated_at)
			values('device-admin',$1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$1::uuid::text,repeat('a',64),'{}',$11,
		         case when $11='accepted' then 1 else 0 end,
		         case when $11='accepted' then '{"accepted":true,"final":false,"endpointId":"test"}'::jsonb else '{}'::jsonb end,
		         now()-make_interval(mins=>$12))`,
			id, project, team, connector, device, operator, approval, action, capability, flag, status, ageMinutes)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	expiredRTK := insertJob("rtk-calibrate", "device.rtk.calibrate", "flighthub.rtk.calibrate", "accepted", 16)
	expiredRelay := insertJob("relay-pair", "device.relay.pair", "flighthub.relay.pair", "accepted", 30)
	expiredMove := insertJob("active-project-update", "device.active-project.update", "flighthub.device-migration", "accepted", 15)
	fresh := insertJob("active-project-update", "device.active-project.update", "flighthub.device-migration", "accepted", 14)
	queued := insertJob("rtk-calibrate", "device.rtk.calibrate", "flighthub.rtk.calibrate", "queued", 30)

	ctx := context.Background()
	queries := sqlcgen.New(f.db)
	for _, want := range []int64{3, 0} {
		if count, err := queries.FHDeviceAdminExpireAccepted(ctx); err != nil || count != want {
			t.Fatalf("expiration updated %d jobs, want %d, err=%v", count, want, err)
		}
	}

	assertState := func(id uuid.UUID, wantStatus, wantCode string, wantAttempts int, wantCompleted, wantUnknown bool) map[string]any {
		t.Helper()
		var status, code string
		var attempts int
		var completed, unknown bool
		var raw []byte
		err := f.db.QueryRow(`select status,coalesce(last_error_code,''),attempt_count,completed_at is not null,
			unknown_at is not null,result_json from connector_device_admin_jobs where id=$1`, id).
			Scan(&status, &code, &attempts, &completed, &unknown, &raw)
		if err != nil {
			t.Fatal(err)
		}
		if status != wantStatus || code != wantCode || attempts != wantAttempts || completed != wantCompleted || unknown != wantUnknown {
			t.Fatalf("state of %s = %s %s attempts=%d completed=%v unknown=%v", id, status, code, attempts, completed, unknown)
		}
		var result map[string]any
		if err := json.Unmarshal(raw, &result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	for _, id := range []uuid.UUID{expiredRTK, expiredRelay, expiredMove} {
		result := assertState(id, "blocked", "result_confirmation_timeout", 1, true, true)
		if result["accepted"] != true || result["final"] != false || result["confirmationTimedOutAt"] == nil || result["endpointId"] != "test" {
			t.Fatalf("timeout result = %#v", result)
		}
	}
	assertState(fresh, "accepted", "", 1, false, false)
	assertState(queued, "queued", "", 0, false, false)

	post := func(project, connector int, id uuid.UUID, body string, want int) {
		t.Helper()
		path := fmt.Sprintf("/api/projects/%d/connectors/dji-flighthub/%d/device-admin-actions/%s/confirm", project, connector, id)
		response := f.request(t, http.MethodPost, path, body)
		defer response.Body.Close()
		if response.StatusCode != want {
			responseBody, _ := io.ReadAll(response.Body)
			t.Fatalf("confirm %s returned %d, want %d: %s", id, response.StatusCode, want, responseBody)
		}
	}
	const success = `{"outcome":"succeeded","note":"  verified in FlightHub  "}`
	const failure = `{"outcome":"failed","note":"verified on site"}`
	post(otherProject, connector, expiredRTK, success, http.StatusConflict)
	post(project, connector+100, expiredRTK, success, http.StatusConflict)
	post(project, connector, queued, success, http.StatusConflict)
	post(project, connector, expiredRTK, `{"outcome":"succeeded","note":" "}`, http.StatusBadRequest)
	if _, err := f.db.Exec("update team_members set role='member' where team_id=$1 and user_id=$2", team, operator); err != nil {
		t.Fatal(err)
	}
	post(project, connector, expiredRTK, success, http.StatusForbidden)
	if _, err := f.db.Exec("update team_members set role='admin' where team_id=$1 and user_id=$2", team, operator); err != nil {
		t.Fatal(err)
	}
	post(project, connector, expiredRTK, success, http.StatusOK)
	post(project, connector, expiredRTK, failure, http.StatusConflict)
	post(project, connector, fresh, failure, http.StatusOK)
	t.Run("concurrent confirmation", func(t *testing.T) {
		path := fmt.Sprintf("/api/projects/%d/connectors/dji-flighthub/%d/device-admin-actions/%s/confirm", project, connector, expiredRelay)
		codes := make(chan int, 2)
		for _, body := range []string{success, failure} {
			go func() {
				code := 0
				defer func() { codes <- code }()
				response := f.request(t, http.MethodPost, path, body)
				defer response.Body.Close()
				code = response.StatusCode
			}()
		}
		first, second := <-codes, <-codes
		if (first != http.StatusOK || second != http.StatusConflict) && (first != http.StatusConflict || second != http.StatusOK) {
			t.Fatalf("concurrent confirmations returned %d and %d", first, second)
		}
	})

	result := assertState(expiredRTK, "succeeded", "", 1, true, false)
	if result["final"] != true || result["confirmationSource"] != "operator" || result["confirmedByUserId"] != float64(operator) ||
		result["confirmationNote"] != "verified in FlightHub" || result["confirmedAt"] == nil || result["confirmationTimedOutAt"] == nil || result["accepted"] != true {
		t.Fatalf("confirmation result = %#v", result)
	}
	assertState(fresh, "failed", "operator_confirmed_failure", 1, true, false)

	var audits, outboxEvents int
	err = f.db.QueryRow(`select (select count(*) from audit_events where action='connector.device-admin.confirm'),
		(select count(*) from outbox_events where event_type='flighthub.device_admin.requested')`).Scan(&audits, &outboxEvents)
	if err != nil || audits != 3 || outboxEvents != 0 {
		t.Fatalf("confirmation audit/events = %d/%d, err=%v", audits, outboxEvents, err)
	}
}
