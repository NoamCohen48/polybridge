# Contributing

See [CLAUDE.md](CLAUDE.md) for the layout and the `make` targets (`make lint test`, `make e2e`, `make site`).

## Cutting a release

1. Set the same version in `sdk/python/pyproject.toml` and `examples/hello-python-sdk/pyproject.toml`.
2. Commit, then tag and push: `git tag v0.1.0 && git push origin v0.1.0`.

The [release workflow](.github/workflows/release.yml) reruns the full CI suite, fails if the tag doesn't match the
package versions, builds the CLI archives and Python wheels (`make preview`) and publishes a GitHub Release.
Versions starting with `0.` or with a suffix such as `-rc1` are marked as pre-releases.
