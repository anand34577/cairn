## What changes

## Why

## How it was checked

- [ ] `go vet ./...` and `go test ./...` pass
- [ ] `cd web && npm test` passes, if the page changed
- [ ] `npm run build` was run and `internal/web/page` is included, if the page changed
- [ ] New words exist in both `internal/text/en.json` and `hi.json`
- [ ] The documents, the wiki pages in `docs/wiki` and `CHANGELOG.md` are up to date
