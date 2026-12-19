## Summary

<!-- What changed and why. Link the issue this resolves. -->

## Type of change

- [ ] Bug fix
- [ ] New feature
- [ ] Refactor or tooling
- [ ] Documentation
- [ ] CI, release or infrastructure

## Verification

- [ ] `mise run ci` passes (gofmt, vet, race tests with coverage, build)
- [ ] `mise run lint` passes (golangci-lint, actionlint, goreleaser check)
- [ ] New or changed behavior is covered by unit tests
- [ ] `CHANGELOG.md` is updated for user-facing changes
- [ ] `README.md` and `README.zh-CN.md` are updated together when user-facing docs change

## Behavior and compatibility

- [ ] Only the CLI-owned `agore.yaml` keys (`version`, `project`, `workspace`, `plugins`) are modified when editing config
- [ ] No custom `AGORE_*` environment variables were introduced
- [ ] Version strings remain canonical without a leading `v` in output, config and paths
- [ ] Release installation remains fail-closed on missing or mismatched SHA-256 checksums

## Notes for reviewers

<!-- Screenshots, migration notes, follow-ups. Redact private data. -->
