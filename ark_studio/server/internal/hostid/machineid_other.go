// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !windows && !darwin

package hostid

func machineID() string { return "" }
