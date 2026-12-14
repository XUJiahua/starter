//go:build linux && amd64

package tunnel

import (
	"bytes"
	"encoding/json"
	"errors"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edgeservice"
)

// Failure-only evidence for the fixed install verb, never a success oracle.
// The original command output and error stay private and retain their semantics.
type nativeInstallObservation struct {
	Verb        string `json:"verb"`
	Stage       string `json:"stage"`
	Code        string `json:"code"`
	ExitCode    *int   `json:"exitCode"`
	ResultValid bool   `json:"resultValid"`
}

func readNativeServiceInvocation(raw []byte, id string, commandErr error) (edgeservice.Result, bool, error) {
	var result edgeservice.Result
	if len(raw) > 8192 || httpinput.Decode(raw, &result) != nil || result.Format != "starter-edge-service/v1" || result.InstanceID != id || !agentmeta.CanonicalUUID(result.RequestID) || result.SlotID != "" && !agentmeta.CanonicalUUID(result.SlotID) {
		return result, false, edgeservice.ErrService
	}
	return result, true, commandErr
}

func observeNativeInstall(result edgeservice.Result, valid bool, commandErr error) nativeInstallObservation {
	out := nativeInstallObservation{Verb: "service-install", Stage: "unknown", Code: "unknown", ResultValid: valid}
	if commandErr == nil {
		zero := 0
		out.ExitCode = &zero
	} else {
		var exit *exec.ExitError
		if errors.As(commandErr, &exit) && exit != nil && exit.ProcessState != nil {
			code := exit.ExitCode()
			if code >= 0 && code <= 255 {
				out.ExitCode = &code
			}
		}
	}
	if valid {
		if result.Stage == "preparation" && edgeservice.InstallPreparationAction(result.Code) != "" {
			out.Stage, out.Code = result.Stage, result.Code
		}
		switch [2]string{result.Stage, result.Code} {
		case [2]string{"platform", "unsupported_platform"}, [2]string{"platform", "invalid_local_approval"}, [2]string{"platform", "service_operation_busy"},
			[2]string{"preparation", "preparation_failed"}, [2]string{"preparation", "retained_installations_require_review"}, [2]string{"preparation", "stop_service_before_install"},
			[2]string{"service_publication", "reload_result_unknown"}, [2]string{"complete", "prepared_not_started"}:
			out.Stage, out.Code = result.Stage, result.Code
		}
	}
	return out
}

func TestNativeInstallInvocationPreservesCommandFailureAndBoundsResult(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	result := edgeservice.Result{Format: "starter-edge-service/v1", InstanceID: id, RequestID: "22222222-2222-4222-8222-222222222222", Stage: "preparation", Code: "preparation_failed"}
	raw, _ := json.Marshal(result)
	commandErr := errors.New("private command error /private/path?token=do-not-project")
	parsed, valid, err := readNativeServiceInvocation(raw, id, commandErr)
	if !valid || err != commandErr || !reflect.DeepEqual(parsed, result) {
		t.Fatal("valid original command failure was replaced")
	}
	boundary := append(append([]byte(nil), raw...), bytes.Repeat([]byte(" "), 8192-len(raw))...)
	if _, valid, err := readNativeServiceInvocation(boundary, id, nil); !valid || err != nil {
		t.Fatal("original exact result bound changed")
	}
	for _, input := range [][]byte{
		nil, append(boundary, ' '), append(append([]byte(nil), raw...), raw...),
		[]byte(strings.Replace(string(raw), `"stage":"preparation"`, `"stage":"preparation","stage":"complete"`, 1)),
		[]byte(strings.Replace(string(raw), `"code":"preparation_failed"`, `"code":17`, 1)),
		[]byte(strings.Replace(string(raw), `"format":"starter-edge-service/v1"`, `"format":"wrong"`, 1)),
		[]byte(strings.Replace(string(raw), id, "33333333-3333-4333-8333-333333333333", 1)),
		[]byte(strings.Replace(string(raw), result.RequestID, "private-invalid-request", 1)),
		[]byte(strings.TrimSuffix(string(raw), "}") + `,"slotId":"private-invalid-slot"}`),
		[]byte(strings.TrimSuffix(string(raw), "}") + `,"unknown":"private-value"}`),
	} {
		_, valid, err := readNativeServiceInvocation(input, id, commandErr)
		if valid || err != edgeservice.ErrService {
			t.Fatal("invalid result changed the original finite rejection")
		}
	}
}

func TestNativeInstallObservationHasOnlyFinitePairsAndNeverErrorText(t *testing.T) {
	for _, pair := range [][2]string{{"platform", "unsupported_platform"}, {"platform", "invalid_local_approval"}, {"platform", "service_operation_busy"}, {"preparation", "preparation_failed"}, {"preparation", "retained_installations_require_review"}, {"preparation", "stop_service_before_install"}, {"service_publication", "reload_result_unknown"}, {"complete", "prepared_not_started"}} {
		out := observeNativeInstall(edgeservice.Result{Stage: pair[0], Code: pair[1]}, true, nil)
		if out.Verb != "service-install" || out.Stage != pair[0] || out.Code != pair[1] || !out.ResultValid || out.ExitCode == nil || *out.ExitCode != 0 {
			t.Fatal("finite service-install result was not retained")
		}
	}
	for _, input := range []struct {
		stage, code string
		valid       bool
	}{{"preparation", "preparation_failed", false}, {"preparation", "unsupported_platform", true}, {"/private/path?token=do-not-project", "private-value", true}, {"complete", "registered_credential_stored", true}} {
		out := observeNativeInstall(edgeservice.Result{Stage: input.stage, Code: input.code, NextAction: "private-advice", PreparedSlots: []string{"private-slot"}}, input.valid, errors.New("private-error"))
		encoded, _ := json.Marshal(out)
		if out.Stage != "unknown" || out.Code != "unknown" || out.ExitCode != nil || bytes.Contains(encoded, []byte("private")) || bytes.Contains(encoded, []byte("token")) {
			t.Fatal("invalid or unrelated install result escaped finite projection")
		}
	}
}

func TestNativeInstallObservationRecordsActualExitWithoutReplacingIt(t *testing.T) {
	// Only a finite unprivileged exit; never a host service/user operation.
	commandErr := exec.Command("sh", "-c", "exit 17").Run()
	out := observeNativeInstall(edgeservice.Result{}, false, commandErr)
	if out.ExitCode == nil || *out.ExitCode != 17 || out.ResultValid {
		t.Fatal("actual bounded child exit was lost")
	}
	encoded, _ := json.Marshal(out)
	var fields map[string]any
	json.Unmarshal(encoded, &fields)
	if len(fields) != 5 {
		t.Fatal("native observation grew beyond the finite install boundary")
	}
	for _, incomplete := range []error{&exec.ExitError{}, (*exec.ExitError)(nil)} {
		if observeNativeInstall(edgeservice.Result{}, false, incomplete).ExitCode != nil {
			t.Fatal("unknown child state became a fabricated exit code")
		}
	}
}

func TestNativeInstallPrecisePreparationPairsAreFinite(t *testing.T) {
	for _, code := range []string{"config_open_failed", "config_credential_directory_mismatch", "ca_pem_rejected", "self_snapshot_rejected", "base_directory_mkdir_failed", "base_record_rejected", "unit_version_conflict", "account_create_failed", "group_identity_mismatch", "state_directory_owner_mismatch", "credential_private_mode_rejected", "credential_identity_rejected"} {
		if edgeservice.InstallPreparationAction(code) == "" {
			t.Fatal("producer does not declare the precise rejection")
		}
		for _, stage := range []string{"preparation", "platform", "service_publication"} {
			out := observeNativeInstall(edgeservice.Result{Stage: stage, Code: code}, true, nil)
			if stage == "preparation" {
				if out.Stage != stage || out.Code != code {
					t.Fatal("exact preparation pair lost from failure projection")
				}
			} else if out.Stage != "unknown" || out.Code != "unknown" {
				t.Fatal("precise code accepted under the wrong stage")
			}
			invalid := observeNativeInstall(edgeservice.Result{Stage: stage, Code: code}, false, nil)
			if invalid.Stage != "unknown" || invalid.Code != "unknown" {
				t.Fatal("invalid result projected a precise rejection")
			}
		}
	}
	for _, code := range []string{"config_arbitrary", "config_open_failed/private-token", "account_create_failed\nsecret", "state_directory_owner_mismatch?token=secret"} {
		out := observeNativeInstall(edgeservice.Result{Stage: "preparation", Code: code}, true, nil)
		if out.Stage != "unknown" || out.Code != "unknown" {
			t.Fatal("arbitrary string escaped exact preparation whitelist")
		}
	}
	if edgeservice.InstallPreparationAction("preparation_failed") != "" || edgeservice.InstallPreparationAction("unknown") != "" {
		t.Fatal("generic/unknown was counted as successfully located")
	}
}
