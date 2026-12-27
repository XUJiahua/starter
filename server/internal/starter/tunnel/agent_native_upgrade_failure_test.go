//go:build linux && (amd64 || arm64)

package tunnel

// Additional real observations inside the existing native case, not a case
// counter or a substitute for the original seven stages and maintenance AND.
// Fields become true only after actual command/state/access assertions.
type nativeFailureRecoveryReport struct {
	Format                    string `json:"format"`
	Mode                      string `json:"mode"`
	BadBundleStage            string `json:"badBundleStage"`
	BadBundleRejected         bool   `json:"badBundleRejected"`
	BadBundleCurrentPID       int    `json:"badBundleCurrentPid"`
	BadBundleCurrentNonce     string `json:"badBundleCurrentNonceHash"`
	BadBundleCurrentUnchanged bool   `json:"badBundleCurrentUnchanged"`
	StoppedBuildID            string `json:"stoppedBuildId"`
	StoppedPID                int    `json:"stoppedPid"`
	StoppedNonce              string `json:"stoppedNonceHash"`
	CandidateInactive         bool   `json:"candidateInactive"`
	RecoveredBuildID          string `json:"recoveredBuildId"`
	RecoveredPID              int    `json:"recoveredPid"`
	RecoveredNonce            string `json:"recoveredNonceHash"`
	AccessVerified            bool   `json:"accessVerified"`
	SecurityPreserved         bool   `json:"securityPreserved"`
	CredentialPreserved       bool   `json:"credentialPreserved"`
}
