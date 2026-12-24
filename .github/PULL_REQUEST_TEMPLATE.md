## What and why

<!-- What changes, and which problem it solves. Link the issue or discussion when there is one. -->

## Checks

- [ ] `gofmt -l .` prints nothing
- [ ] `go vet ./...` and `go test ./...` pass
- [ ] `go run ./cmd/goltdiff` still reports 250 records, 250 pass, 0 mismatch, 0 unimplemented
- [ ] a behaviour change has a test that measures it (unit test, fixture or corpus record)
- [ ] documentation is updated when a command, flag, report field or documented behaviour changes
- [ ] `(cd plugins/vscode-golt && node --test)` passes when the extension changed
- [ ] `node tools/checkplayground/check-examples.js` passes when web/ or cmd/goltwasm changed (build steps in CONTRIBUTING.md)
- [ ] the copies under `.claude/`, `.github/` and `.qoder/` match `.agents/skills/` when a skill changed

## Notes

<!-- Fixtures, screenshots, design trade-offs, or anything else a reviewer should know. -->
