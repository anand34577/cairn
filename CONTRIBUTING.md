# Contributing

Bug reports, fixes and translations are welcome. For a larger change, open an issue first so we can agree on the direction before you spend an evening on it.

## Set up

You need Go 1.26 or newer. To change the page you also need Node.js 26 and Chrome, which the browser tests use.

```bash
go build -o cairn.exe ./cmd/cairn    # on Linux and macOS: -o cairn
./cairn.exe demo
```

`demo` opens Cairn with an invented small business and no AI, in a temporary folder. Nothing you do there touches your own Cairn.

To work on the page:

```bash
cd web
npm install
npm run build
```

The build goes into `internal/web/page`, and Go puts it into the program. Commit the built page together with its source. The checks on GitHub compare the two.

## Tests

```bash
go vet ./...
go test ./internal/...        # a few seconds
go test ./test/acceptance     # about a minute
cd web && npm test            # about a minute, in a real Chrome
```

The same acceptance tests run on PostgreSQL if you give them a server that may create databases:

```bash
CAIRN_TEST_POSTGRES=postgres://user@localhost:5432/postgres CAIRN_TEST_ON=postgres go test ./test/acceptance
```

No test needs an AI key. A scripted model plays the AI, including one that obeys every attacker.

## Rules the tests enforce

- Only a few packages may open network connections or start programs. Everything else has to go through the Gate. `test/acceptance/rules_test.go` holds the list.
- Every sentence a person sees lives in `internal/text`, in English and Hindi. A missing translation fails the build. If you don't speak Hindi, say so in the pull request and somebody will help.
- A new action needs a kind (look, undoable, careful or never), a destination and a check that shows it happened.
- The size and speed limits in [Requirements, section 1.6](docs/1-requirements.md#16-quality-requirements) hold for every change.

## Commits

Short, in the present tense, with a type in front: `fix(gate): release the reservation when a call times out`.

By contributing you agree that your work is published under the [MIT licence](LICENSE).
