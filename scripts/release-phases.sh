# Sourced by the fixed release script. Observation never changes its exit status.
# No command, argument, path, stderr or environment value is emitted.
release_current_phase=source-output
release_phase_record() {
  local code=$1
  if [[ -n "${STARTER_RELEASE_PHASE_FILE:-}" ]]; then
    { printf '{"phase":"%s","exitCode":%d}\n' "$release_current_phase" "$code" >> "$STARTER_RELEASE_PHASE_FILE"; } 2>/dev/null || :
  fi
  return 0
}
release_phase() {
  release_phase_record 0
  release_current_phase=$1
}
release_phase_exit() {
  local code=$1
  release_phase_record "$code"
  return "$code"
}
trap 'release_phase_exit "$?"' EXIT
