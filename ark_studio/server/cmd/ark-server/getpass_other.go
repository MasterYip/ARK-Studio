// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows && !linux

package main

func getpass(prompt string) (string, error) { return readStdinLine(prompt) }
