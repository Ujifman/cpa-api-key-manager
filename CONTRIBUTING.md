# Contributing

The Go package, its tests and the embedded interface live in `src/`. Run `go vet ./...` and `go test -race ./...` from the repository root with Go 1.26 and a C compiler.

Use [the build instructions](README.md#build-and-release) before opening a pull request. The Docker build runs `go vet`, race-enabled Go tests and an offline integration test with CPA v8.1.28. It loads the packaged library and verifies key operations and persistence across a restart.

- Include a regression test and update the relevant [OpenSpec requirements](https://github.com/Ujifman/cpa-api-key-manager/tree/HEAD/openspec/specs/) for behavior changes.
- Update all seven translations for new interface strings. Run the Chrome test and check narrow screens.
- Use synthetic credentials and reserved example domains in fixtures. Remove credentials, account names and private addresses from logs and screenshots.
- Describe the affected versions, architecture, expected behavior, reproduction steps and checks performed.

Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).
