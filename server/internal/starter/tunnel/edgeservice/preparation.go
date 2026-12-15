package edgeservice

// InstallPreparationAction is the exact finite pre-slot rejection vocabulary.
// An empty result means unknown/generic, never a successfully located failure.
// Actions ask the local operator to inspect; none authorizes an automatic repair.
func InstallPreparationAction(code string) string {
	switch code {
	case "config_open_failed",
		"config_stat_failed",
		"config_type_rejected",
		"config_size_rejected",
		"config_writable_mode_rejected",
		"config_read_failed",
		"config_read_limit_exceeded",
		"config_parse_rejected",
		"config_credential_directory_mismatch",
		"config_credential_name_rejected":
		return "check_local_config"
	case "ca_open_failed",
		"ca_stat_failed",
		"ca_type_rejected",
		"ca_size_rejected",
		"ca_writable_mode_rejected",
		"ca_read_failed",
		"ca_read_limit_exceeded",
		"ca_pem_rejected":
		return "check_control_ca_bundle"
	case "self_open_failed",
		"self_snapshot_rejected":
		return "verify_approved_binary"
	case "base_directory_path_component_rejected",
		"base_directory_lookup_failed",
		"base_directory_mkdir_failed",
		"base_directory_chown_failed",
		"base_directory_chmod_failed",
		"base_directory_created_stat_failed",
		"base_directory_type_rejected",
		"base_directory_symlink_rejected",
		"base_directory_writable_mode_rejected",
		"base_directory_owner_mismatch",
		"base_directory_mode_mismatch",
		"base_entries_read_failed",
		"base_record_rejected",
		"base_version_exhausted":
		return "inspect_local_installation"
	case "retained_installations_require_review":
		return "review_retained_installations"
	case "unit_record_rejected",
		"unit_version_conflict",
		"unit_inactive_unconfirmed",
		"unit_lookup_failed",
		"unit_expected_missing":
		return "inspect_service_status"
	case "account_lookup_failed",
		"account_create_failed",
		"account_recheck_failed",
		"account_ownership_rejected",
		"group_lookup_failed",
		"group_identity_mismatch",
		"account_uid_invalid",
		"group_gid_invalid",
		"account_root_uid_rejected",
		"group_root_gid_rejected":
		return "inspect_dedicated_service_account"
	case "state_directory_path_component_rejected",
		"state_directory_lookup_failed",
		"state_directory_mkdir_failed",
		"state_directory_chown_failed",
		"state_directory_chmod_failed",
		"state_directory_created_stat_failed",
		"state_directory_type_rejected",
		"state_directory_symlink_rejected",
		"state_directory_writable_mode_rejected",
		"state_directory_owner_mismatch",
		"state_directory_mode_mismatch",
		"credential_open_failed",
		"credential_stat_failed",
		"credential_type_rejected",
		"credential_size_rejected",
		"credential_writable_mode_rejected",
		"credential_read_failed",
		"credential_read_limit_exceeded",
		"credential_owner_mismatch",
		"credential_private_mode_rejected",
		"credential_identity_rejected",
		"credential_lookup_failed":
		return "inspect_private_runtime_state"
	}
	return ""
}

// Preserve the original error object and all identity/version/slot fields.
// Unknown internal classifications fail closed without emitting arbitrary text.
func preparationFailure(out Result, code string, err error) (Result, error) {
	out.Stage, out.Code, out.NextAction = "preparation", "preparation_failed", "inspect_local_service"
	if action := InstallPreparationAction(code); action != "" {
		out.Code, out.NextAction = code, action
	}
	return out, err
}
