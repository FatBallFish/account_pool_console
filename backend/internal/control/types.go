package control

import "github.com/FatBallFish/account_pool_console/backend/internal/storage"

const (
	ControlStateUnmanaged           = "unmanaged"
	ControlStateObserving           = "observing"
	ControlStateManagedHealthy      = "managed_healthy"
	ControlStateSuspect             = "suspect"
	ControlStateTempUnschedulable   = "temp_unschedulable"
	ControlStateTemporarilyDisabled = "temporarily_disabled"
	ControlStateRecovering          = "recovering"
	ControlStateRestored            = "restored"
	ControlStateManualPaused        = "manual_paused"
)

func CanApplyAutomaticAction(state storage.AccountControlStateRecord) bool {
	return state.MonitorEnabled &&
		state.Managed &&
		!state.ManualPaused &&
		state.ControlState != ControlStateUnmanaged &&
		state.ControlState != ControlStateObserving
}
