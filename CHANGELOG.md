# Changelog

## [2.1.4](https://github.com/thedavidweng/jobs-cli/compare/v2.1.3...v2.1.4) (2026-12-25)


### Performance

* **apply:** stream attachment artifacts, Greenhouse multipart, reuse inspection on submit ([#77](https://github.com/thedavidweng/jobs-cli/issues/77)) ([b2bda74](https://github.com/thedavidweng/jobs-cli/commit/b2bda741aa64201eaf07d8c45f6cd461f8588c7d))
* shared htmlscan extraction module and pipelined board hydration ([#78](https://github.com/thedavidweng/jobs-cli/issues/78)) ([a588d2a](https://github.com/thedavidweng/jobs-cli/commit/a588d2a18bb2fdeb37b2b16169c364bf39913a4c))

## [2.1.3](https://github.com/thedavidweng/jobs-cli/compare/v2.1.2...v2.1.3) (2026-12-13)


### Performance

* cache resume schema and streamline voyager encoding ([#70](https://github.com/thedavidweng/jobs-cli/issues/70)) ([72aaf34](https://github.com/thedavidweng/jobs-cli/commit/72aaf34b365237afe1a16b04dfac910467864c18))


### Refactoring

* **greenhouse:** decompose provider god-file ([#68](https://github.com/thedavidweng/jobs-cli/issues/68)) ([3c7dd8e](https://github.com/thedavidweng/jobs-cli/commit/3c7dd8e4cc12f1e1ba4e0ff2a9c2c50904a2a201))

## [2.1.2](https://github.com/thedavidweng/jobs-cli/compare/v2.1.1...v2.1.2) (2026-10-26)


### Bug Fixes

* **ci:** select the exact source-built linter binary ([65f4165](https://github.com/thedavidweng/jobs-cli/commit/65f4165ac84b38583b6ecbd0e523d017601f2b4e))
* **homebrew:** remove quarantine bypass from cask generation ([654ba3b](https://github.com/thedavidweng/jobs-cli/commit/654ba3bbb00954aa2567e9b552aa64e669ccc7c9))
* **packaging:** isolate executed archive paths per target ([bc8686a](https://github.com/thedavidweng/jobs-cli/commit/bc8686a4143bcecc28310b3364ed2a75fd760b9e))
* **packaging:** retain Linux cask downloads and invoke pinned action ([a8c541a](https://github.com/thedavidweng/jobs-cli/commit/a8c541adf09873d79c204b5102d3423d212c73f3))
* **packaging:** verify actual toolchain and diagnostic evidence ([f61a8ab](https://github.com/thedavidweng/jobs-cli/commit/f61a8abc4325037b472f78c0911f3b4f16107932))
* **release:** retain notarization rejection diagnostics and add acceptance mode ([90c80bd](https://github.com/thedavidweng/jobs-cli/commit/90c80bd7425cae7219f0de672d93f3f1ec305d6d))
* **release:** sign and notarize macOS binaries ([18ccf33](https://github.com/thedavidweng/jobs-cli/commit/18ccf339f47a778eab4155df1844eb6042a4d853))
* **release:** sign and notarize macOS binaries ([a8bbd57](https://github.com/thedavidweng/jobs-cli/commit/a8bbd57f4c62996a2660d0b17f1f1a995027ce15))
* **release:** verify all shipped Darwin archives on native runners ([f8395f7](https://github.com/thedavidweng/jobs-cli/commit/f8395f7688e074c77537f9ff24e0c1520e53f076))
* **release:** verify notarization explicitly for every Mach-O slice ([24a4706](https://github.com/thedavidweng/jobs-cli/commit/24a47069147751491acbc95ae72cde42dc12d6f2))


### Documentation

* **release:** explain no-publish signing acceptance ([5f04b08](https://github.com/thedavidweng/jobs-cli/commit/5f04b085af68aa0bd9516b70e89f120e00952f1e))
* **release:** record native Linux UPX rejection evidence ([dc0da5a](https://github.com/thedavidweng/jobs-cli/commit/dc0da5a63bb46bef5df57673898345118e26cf33))

## [2.1.1](https://github.com/thedavidweng/jobs-cli/compare/v2.1.0...v2.1.1) (2026-10-11)


### Bug Fixes

* **linkedin:** handle jobCardUnion and included-entity reference shapes in Voyager search ([bc44117](https://github.com/thedavidweng/jobs-cli/commit/bc44117812e368cabd0ea2aed99c24e424a1d64d))
* **linkedin:** handle jobCardUnion and included-entity reference shapes in Voyager search ([3fee7ae](https://github.com/thedavidweng/jobs-cli/commit/3fee7aee96aec411d4f8e11336c0588ca0e30e2a))

## [2.1.0](https://github.com/thedavidweng/jobs-cli/compare/v2.0.2...v2.1.0) (2026-09-30)


### Features

* add local discovery sources and JSON Resume Workday applications ([#24](https://github.com/thedavidweng/jobs-cli/issues/24)) ([1d883e4](https://github.com/thedavidweng/jobs-cli/commit/1d883e424a52393f7ca89014920ac24ccfadabf8))


### Bug Fixes

* remove the PATH block when install.sh uninstalls ([4b948f3](https://github.com/thedavidweng/jobs-cli/commit/4b948f3cc6ad8b857fc5895b7b043a2fa4ad4d02))
* stop install.ps1 from rewriting the user Path ([ef2f6da](https://github.com/thedavidweng/jobs-cli/commit/ef2f6da4d08f79d0f37867fbe2a0940c10c8c5b4))


### Documentation

* clarify Indeed Apply handoff and automation constraints ([eda8e41](https://github.com/thedavidweng/jobs-cli/commit/eda8e41fb949d1d82dbe113aac9543de81900c43))

## [2.0.2](https://github.com/thedavidweng/jobs-cli/compare/v2.0.1...v2.0.2) (2026-09-28)


### Bug Fixes

* stop doctor from warning about a fresh install ([f58f1c4](https://github.com/thedavidweng/jobs-cli/commit/f58f1c4a46af51196d4b595eed7a33e80aac4a90))


### Documentation

* add install scripts and a license, and streamline the README ([1609738](https://github.com/thedavidweng/jobs-cli/commit/16097387ade20b5bea7b816cca60fc1771cba4f6))
* point the agent skill at the install scripts ([53401bd](https://github.com/thedavidweng/jobs-cli/commit/53401bd0ff509e7c394488efa9582d6e162f5220))

## [2.0.1](https://github.com/thedavidweng/jobs-cli/compare/v2.0.0...v2.0.1) (2026-09-27)


### Bug Fixes

* use the /v2 module path so go install finds v2 releases ([a31a20e](https://github.com/thedavidweng/jobs-cli/commit/a31a20e02f5b3ab81abfd862d211aadb2a7405b6))

## [2.0.0](https://github.com/thedavidweng/jobs-cli/compare/v1.0.0...v2.0.0) (2026-09-27)


### ⚠ BREAKING CHANGES

* Indeed search has no default market. Pass --country, end --location with a US state, Canadian province, or country, or set JOBS_COUNTRY or the profile country; otherwise the indeed partition fails with MARKET_REQUIRED. A market named by --location now outranks JOBS_COUNTRY and the profile, --locale no longer chooses the country, and configured locales apply only when their region is the market.

### Features

* add headless LinkedIn session import with shared validation ([6c5ed81](https://github.com/thedavidweng/jobs-cli/commit/6c5ed81a5be0b28447023747bf2b26431209c08c)), closes [#17](https://github.com/thedavidweng/jobs-cli/issues/17)
* resolve the Indeed market per search with no US default ([5f49e5c](https://github.com/thedavidweng/jobs-cli/commit/5f49e5cbce5f9c718573d4db2800249c481ce2f4))


### Bug Fixes

* address two-axis code review findings from issues [#16](https://github.com/thedavidweng/jobs-cli/issues/16)-[#18](https://github.com/thedavidweng/jobs-cli/issues/18) ([ca3ce44](https://github.com/thedavidweng/jobs-cli/commit/ca3ce44c1477579cac33b0a56c174e28b0c64fed))
* derive sources status provider capabilities from the resolver table ([6286472](https://github.com/thedavidweng/jobs-cli/commit/62864729827bbd9e144567e20baad457abb419a4)), closes [#18](https://github.com/thedavidweng/jobs-cli/issues/18)


### Documentation

* add agent setup skill and one-line README prompt ([a1171fa](https://github.com/thedavidweng/jobs-cli/commit/a1171fad75df2d8e8c0bba265ed7beb55810f42b))
* add Indeed no-login note to sources status and fix spec config paths ([2bfcba4](https://github.com/thedavidweng/jobs-cli/commit/2bfcba4c2985aecf5bfb357755213c1e4af260be))
* backfill the 1.0.0 changelog with the initial release content ([3806021](https://github.com/thedavidweng/jobs-cli/commit/38060214cb097b6c52544aa6533031ee6e670288))
* clarify Go prerequisite, Indeed discovery auth, version provenance, and config paths ([2b6169d](https://github.com/thedavidweng/jobs-cli/commit/2b6169dffab9743cdb10cb67129613bd7d09dbc8)), closes [#16](https://github.com/thedavidweng/jobs-cli/issues/16)
* update install instructions for the v1.0.0 release ([336978c](https://github.com/thedavidweng/jobs-cli/commit/336978c4335b34c92878fa6b03e04eaf20292f83))

## 1.0.0 (2026-09-27)

Initial release of `jobs-cli`: a single-binary, agent-friendly CLI for discovering jobs and applying through supported application providers. Discovery (the Source) and the application provider are routed independently.

### Discovery

- Indeed GraphQL search with market- and locale-aware queries and partitioned results
- LinkedIn Guest search and job detail without authentication
- Authenticated LinkedIn Voyager search and job detail behind an explicit flag

### Application providers

- ATS resolution for Greenhouse, Lever, Ashby, Workday, SmartRecruiters, iCIMS, and external application pages, with a redirect policy for shortened job links
- Greenhouse native apply: `apply inspect`, `apply prepare` with an artifact manifest, and `apply submit` with remote validation
- LinkedIn Voyager client with Easy Apply gating

### Auth and sessions

- Guided LinkedIn session import from local browser cookies (`auth linkedin login`), stored with `0600` permissions; `auth status` and `auth logout` complete the session lifecycle

### CLI contract

- Stable JSON envelopes, exit codes, and machine-readable diagnostics for every command
- Safety gates for remote mutations: `--read-only`, `--dry-run`, and `--confirm`
- Named profiles in `~/.jobs-cli/config.yaml` driving Indeed market, country, and locale defaults
- Command surface: `search`, `show`, `resolve`, `apply inspect | prepare | submit`, `auth status | linkedin login | logout`, `sources status`, `doctor`, `version`, `completion`

### Engineering

- The full quality gate (formatting, build, tests, lint, conventions) runs on Linux, macOS, and Windows
- Release automation with Release Please, GoReleaser archives and checksums, and a Homebrew tap cask

### Bug Fixes

* assert session file permissions only on Unix platforms ([e7596f8](https://github.com/thedavidweng/jobs-cli/commit/e7596f86aa05b40f1ff8896a46b095fba3cc8985))
