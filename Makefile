# Copyright (c) 2026 Raymon Yip (MasterYip).
# SPDX-License-Identifier: AGPL-3.0-only
# Unified development and verification targets for ARK Studio.

SHELL := /usr/bin/env bash
export PATH := $(HOME)/ark-dev/go/bin:$(HOME)/.cargo/bin:$(PATH)

.PHONY: hooks check-fast preflight preflight-staged preflight-push test-go test-js tighten-ratchets deploy-local

hooks:
	bash scripts/dev/install-hooks.sh

check-fast:
	bash scripts/dev/verify_consistency.sh --fast

preflight:
	python3 -B scripts/dev/preflight.py --pr

preflight-staged:
	python3 -B scripts/dev/preflight.py --staged

preflight-push:
	python3 -B scripts/dev/preflight.py --push

test-go:
	cd ark_studio/server && go vet ./... && go test -race ./internal/archtest ./internal/agentdocs ./internal/chat ./internal/resources ./internal/api/gpu

test-js:
	python3 -B -c 'import glob, json, os, subprocess, sys; from pathlib import Path; base = json.loads(Path("scripts/dev/arch_ratchet_baseline.json").read_text(encoding="utf-8")); skip = set(base.get("known_drifted_js_tests", [])); tests = [t for t in sorted(glob.glob("tests/js/*.test.mjs")) if t not in skip]; env = {**os.environ, "NODE_OPTIONS": "--experimental-vm-modules"}; sys.exit(subprocess.run(["node", "--test", "--test-concurrency=16", "--test-reporter=dot", *tests], env=env).returncode)'

tighten-ratchets:
	python3 -B scripts/dev/arch_ratchet.py --tighten
	@if [ -f ark_studio/android/scripts/perf_ratchet.py ]; then python3 -B ark_studio/android/scripts/perf_ratchet.py --tighten; fi

deploy-local:
	bash scripts/dev/deploy_local.sh
