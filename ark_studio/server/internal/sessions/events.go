// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

// SessionEvent is the strongly typed lifecycle event delivered to
// Manager.OnChange. Using a dedicated enum type (rather than bare strings)
// ensures the Go compiler rejects arbitrary literals and makes side-effect
// boundaries (turn updates vs. process exit vs. explicit close/delete)
// unmistakable at every call site (T-0471).
type SessionEvent uint8

const (
	// EventSessionUpdated reports metadata or stream state changes.
	EventSessionUpdated SessionEvent = iota + 1
	// EventTurnEnded reports that a single turn finished or had its turn_end
	// verdict asynchronously upgraded by TurnInspector.
	EventTurnEnded
	// EventProcessExited reports that the session's child process exited.
	// Open sessions keep their agent tokens across process exits.
	EventProcessExited
	// EventSessionRenamed reports that the session title changed.
	EventSessionRenamed
	// EventSessionClosed reports that a person explicitly closed the session
	// (revokes session agent tokens).
	EventSessionClosed
	// EventSessionDeleted reports that the session was deleted
	// (revokes session agent tokens and removes mirrors).
	EventSessionDeleted
)

// String returns the canonical event label for logging and diagnostics.
func (e SessionEvent) String() string {
	switch e {
	case EventSessionUpdated:
		return "update"
	case EventTurnEnded:
		return "turn"
	case EventProcessExited:
		return "finish"
	case EventSessionRenamed:
		return "rename"
	case EventSessionClosed:
		return "close"
	case EventSessionDeleted:
		return "delete"
	default:
		return "unknown"
	}
}
