# Contributing to GoTaurus

Thanks for helping. GoTaurus is young, so there's room for contributions of every size: bug reports, docs fixes, tests, examples and features.

## Before you start

- **Bugs and small fixes:** open a pull request directly. A failing test that shows the bug is the best start.
- **New features or API changes:** open an issue first to discuss the idea. It saves you from building something that doesn't fit the roadmap.
- **Security problems:** don't open a public issue. Follow [SECURITY.md](SECURITY.md).

## Set up

You need Go 1.22 or newer.

```sh
git clone https://github.com/ibrarli/gotaurus.git
cd gotaurus
go test ./...
```

Try the example app with `go run ./examples/hello`.

## Making a change

1. Fork the repository and create a branch from `main`.
2. Make your change, with tests. Every behaviour a user can rely on should have a test.
3. Run the same checks as CI:

   ```sh
   gofmt -l .          # should print nothing
   go vet ./...
   go test -race ./...
   ```

4. Update the README or the docs if you changed something users can see.
5. Open a pull request that explains what changed and why.

## Design rules

These keep GoTaurus simple to use and simple to maintain:

- **Standard library first.** The core has no third-party dependencies. Optional features that need one go in their own package.
- **Stay compatible with `net/http`.** An app is an `http.Handler`, and that should always stay true.
- **Return errors, don't panic.** Panics are only for programming mistakes found at startup, such as a duplicate route.
- **Never leak internal errors to clients.** Show safe messages; log the details.
- **Document every exported name**, in plain words, with an example where it helps.

## Commit messages

Write a short summary line in the imperative mood, such as `Add QueryInt helper`, then a blank line and more detail if needed.

## Code of conduct

Be kind and respectful. Assume good intent, give helpful feedback, and remember there's a person on the other side of every issue and review.
