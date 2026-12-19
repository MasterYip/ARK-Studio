// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !race

package server

// raceEnabled reports whether this test binary was built with -race.  The
// race detector instruments every memory access, so wall-clock latency
// ratchets are enforced only by the non-race performance gate (T-0827).
func raceEnabled() bool { return false }
