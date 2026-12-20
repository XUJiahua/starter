package identitystore

// These wire values are also read by browser/fixture checks. Keep one source.
const (
	OIDCCookieName                   = "starter_oidc"
	ControlOIDCCookieName            = "starter_control_oidc"
	ControlOIDCFlowCookieName        = "starter_control_oidc_flow"
	OIDCFlowCookieName               = "starter_oidc_flow"
	OIDCLogoutStateCookieName        = "starter_oidc_logout_state"
	ControlOIDCLogoutStateCookieName = "starter_control_oidc_logout_state"
	SecureCookiePrefix               = "__Host-"
	EncryptionKeyBytes               = 32
)

// ValidSessionHash bounds a trusted server-side reference; a hash is never a
// client credential. HTTP authentication continues to accept only opaque tokens.
func ValidSessionHash(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
