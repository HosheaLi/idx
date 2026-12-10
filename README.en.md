# idx — one repository, two packages

[English](README.en.md) | [中文](README.md)

`idx` maintains a **self-verifying code index** (`INDEX.md`) at a project root, so AI
coding agents can build global context with the fewest tokens. This repository ships
two independent artifacts: the **index engine** and the **DSH plugin**.

## Repository layout

| Directory | Artifact | Stack | Entry points |
|---|---|---|---|
| [`cli/`](cli/README.md) | `idx` / `idx-mcp` | Go 1.26+ | [`cli/README.md`](cli/README.md), [`cli/ARCHITECTURE.md`](cli/ARCHITECTURE.md) |
| [`plugin/dsh-idx/`](plugin/dsh-idx/README.md) | DSH plugin `dsh-idx` | Node ESM (no build step, Node ≥ 22) | [`plugin/dsh-idx/README.md`](plugin/dsh-idx/README.md) |

The two artifacts live on different layers. The plugin depends on the engine through
the `idx` **command-line contract** (exit codes, `status --json` fields, summary lines);
it does **not** import engine sources. The subproject READMEs and design documents are
currently written in Chinese.

**Why one repository?** Changes often span both sides — for example, "remove a
workspace" touches both `idx repos rm` and the panel's delete/cleanup path. Keeping
them together lets a contract and its consumer be reviewed in the same commit instead
of landing half of a change.

## Quick start

```bash
# Engine: build and run all checks
cd cli && make check && go build -o ~/go/bin/idx ./cmd/idx

# Plugin: unit tests (Node ≥ 22, zero third-party dependencies)
cd plugin/dsh-idx && npm test
```

The plugin is installed from a local directory: the DSH profile's
`node_modules/dsh-idx` points at `plugin/dsh-idx` in this repository, and the absolute
path is registered in the profile's `cordis.patch.yml`. Update both places after moving
the repository (or reinstall the plugin).

## Verification

```bash
make check          # = cli's make check (gofmt/vet/doc-check/test) + plugin node --test
make cli-check      # engine only
make plugin-test    # plugin only
```

The index itself (`INDEX.md`) lives at the **repository root** and covers both `cli/`
and `plugin/`. Read entries with `idx read <path>`; refresh with `idx sync` (calls a
paid model; use as needed).

## Requirements

- Go 1.26+ (engine and checks)
- Node ≥ 22 (plugin tests; the DSH host provides the runtime)
- `git` ≥ 2.30 or the `svn` CLI (optional; directories without version control use the
  `dir` backend, which has zero external dependencies)

## License

- `cli/`: Apache-2.0 (see [`LICENSE`](LICENSE) and [`NOTICE`](NOTICE) at the root).
- `plugin/dsh-idx/`: MIT (see [`plugin/dsh-idx/LICENSE`](plugin/dsh-idx/LICENSE) and the
  `license` field in `package.json`).
