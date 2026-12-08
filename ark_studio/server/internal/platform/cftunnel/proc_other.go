// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows && !linux

package cftunnel

import "os/exec"

func prepare(*exec.Cmd) {}

func adopt(*exec.Cmd) {}
