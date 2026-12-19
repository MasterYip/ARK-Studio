## Summary

<!-- What does this change and why? Link the issue or task it addresses. -->

## Testing

<!-- Commands you ran and their results. -->

- [ ] `python3 -B scripts/dev/preflight.py --pr` (or `bash scripts/dev/verify_consistency.sh`)
- [ ] Go backend: `cd ark_studio/server && go vet ./... && go test -race ./internal/archtest ./internal/agentdocs`
- [ ] Web JS & i18n: `python3 -B scripts/dev/i18n_audit.py` and active `tests/js/*.test.mjs`
- [ ] Formatting & hygiene: `cd ark_studio/server && gofmt -l ./cmd ./internal` (empty) and `node scripts/release/check-hosts.mjs`

## Checklist

- [ ] Tests added or updated for changed behaviour
- [ ] Relevant guide under `docs/` updated (run `go generate ./internal/agentdocs` if `docs/agents/` changed)
- [ ] `ark_studio/web/sw.js` updated (and `CACHE_VERSION` bumped) if new web modules were added
- [ ] `CHANGELOG.md` updated under `Unreleased`
- [ ] No private data (addresses, tokens, user names, paths, project content)
