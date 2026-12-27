//go:build !linux || (!amd64 && !arm64)

package edgeservice

import "context"

func Install(context.Context, InstallInput) (Result, error) {
	return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "unsupported_platform"}, ErrUnsupported
}
func Inspect(context.Context, string) (Result, error) {
	return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "unsupported_platform"}, ErrUnsupported
}
func Action(context.Context, string, string, int64) (Result, error) {
	return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "unsupported_platform"}, ErrUnsupported
}
func Enroll(context.Context, string, string, func(context.Context) ([]byte, error)) (Result, error) {
	return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "unsupported_platform"}, ErrUnsupported
}
func CleanPreparation(context.Context, string, string) (Result, error) {
	return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "unsupported_platform"}, ErrUnsupported
}

func Upgrade(ctx context.Context, verb string, in UpgradeInput) (Result, error) {
	if ctx == nil || !validUpgradeInput(verb, in) {
		return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "invalid_upgrade_request"}, ErrService
	}
	return Result{Format: "starter-edge-service/v1", Stage: "platform", Code: "unsupported_platform"}, ErrUnsupported
}
