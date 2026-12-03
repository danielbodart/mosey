//go:build soak

package server

// soakBuild passes MOSEY_SOAK_* to the roles, so a soak can pick their
// sandbox action (server.md §9). A release build passes nothing.
const soakBuild = true

// churn runs churnLoop in a soak build only: a release role does not
// churn.
func churn() { churnLoop() }
