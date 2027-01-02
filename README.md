# brief

A single-binary CLI tool that detects a software project's toolchain, configuration, and conventions, then outputs a structured report.

brief answers the bootstrap questions every AI coding agent, new contributor, and CI pipeline faces: what language is this, how do I install dependencies, how do I run the tests, what linter is configured.

It does not score, grade, or judge. It reports facts.

## Use with AI coding agents

Add this to your `CLAUDE.md`, `agents.md`, or equivalent agent instructions file:

```
Before starting work on this project, run `brief .` to understand the toolchain,
test commands, linters, and project conventions. If on a branch, also run
`brief diff` to see which parts of the toolchain are affected by your changes.
```

The agent will get back structured information about the project's language, package manager, test runner, linter, formatter, build tools, and more, so it doesn't have to guess or ask you. On a feature branch, `brief diff` narrows that down to just the tools relevant to what's been changed, so the agent knows which linters to run, which test frameworks matter, and which config files are in play.

To let Claude Code run `brief` without prompting for approval each time, add this to `~/.claude/settings.json`:

```json
{
  "permissions": {
    "allow": ["Bash(brief *)"]
  }
}
```

## Install

```
brew install git-pkgs/git-pkgs/brief
```

Or with Go:

```
go install github.com/git-pkgs/brief/cmd/brief@latest
```

Or download a binary from [releases](https://github.com/git-pkgs/brief/releases).

## Usage

```
brief [flags] [path | url]        Detect project toolchain
brief diff [flags] [ref1] [ref2]  Detect only what changed between refs
brief inspect [flags] <artifact>  Inspect native objects in a binary or archive
brief missing [flags] [path]      Show recommended tooling gaps
brief threat-model [flags] [path] Threat categories implied by detected stack
brief sinks [flags] [path]        Dangerous functions in detected tools
brief enrich [flags] [path]       Detect and enrich with external data
brief outline [flags] [path|url]  Pack source tree into one document for an LLM
brief list tools                  All tools in the knowledge base
brief list ecosystems             Supported ecosystems
brief schema                      JSON output schema
brief completion <shell>          Completion script for bash, zsh, fish or powershell
brief help [command]              Help for any command
```

A subcommand has to be the first argument. Anywhere else the same word is a path, so `brief --json list` scans a directory called `list`, and `brief ./help` scans one called `help`. Flags can go before or after the path and are accepted with one dash or two.

Works on local paths, git URLs, and registry packages:

```
brief .                                       Local directory
brief /path/to/project                        Any local path
brief https://github.com/expressjs/express    Git URL (cloned to temp dir)
brief npm:express                             Registry package (resolved to source repo)
brief gem:rails
brief crate:serde
brief pypi:requests
```

Local scans inspect up to eight directory levels and 10,000 filesystem entries by default. Use `--scan-depth N` or `--scan-limit N` to change those bounds. External line counters have a two-second limit, configurable with `--line-count-timeout D`, and reports mark truncated scans. Set any of these three values to `0` to remove that bound. Use `--skip dir1,dir2` to add directory exclusions, or `--tracked` to consider only files tracked by Git. `--include-submodules` scans initialized Git submodules recursively, including one below an otherwise skipped directory such as `vendor/`; neighboring vendored files and missing submodule worktrees stay excluded. When Rust source exists without a root `Cargo.toml`, brief uses the shallowest `Cargo.toml` within the scan depth as an additional manifest root. Cargo workspace member manifests are also checked for tool configuration.

Path roles filter the files used as detection evidence. Fixtures, vendored files, caches and build output do not contribute tools or dependencies. Language file matching also excludes generated files, tests, examples, benchmarks, fuzz targets, documentation and helper scripts. Ranking, inferred style and inferred source directories use the remaining source-role files and unclassified paths such as `main.go`. Project manifests can establish a language without counting as source files. Test files remain available for test-tool detection, and generated lockfiles remain dependency evidence. These filters do not change external line-count totals.

The bounded scan respects `.gitignore` rules in the directories it visits and their ancestors up to the Git worktree root. It also reads the repository's `.git/info/exclude` and skips the machine-specific `core.excludesFile`. Ignored untracked paths are excluded from detection, while tracked source and new files that are not ignored remain available. Each included submodule uses its own rules.

Remote sources are shallow-cloned by default. Use `--depth 0` for a full clone, `--keep` to preserve the clone, or `--dir ./somewhere` to clone into a specific directory. Use `--cache ./cache` to keep one shallow checkout per HTTPS URL and reuse it across runs. Cache mode cannot be combined with `--depth 0` or `--dir`.

Use `brief --json --notebooks .` to add Jupyter code-cell statistics. The `notebooks` field reports kernel language and its metadata source, code cells, physical source lines and bytes, with saved-output bytes kept separate. `output_bytes` counts the original serialized JSON for code-cell `outputs` fields, including JSON syntax and whitespace. It supports notebook formats 3 and 4, follows scan exclusions and reports malformed or oversized files. Parsing is limited to 32 files, 8.39 MB per file and 33.55 MB read in total. Opt-in scans can detect known kernel languages when code cells are present and the notebooks meet the existing language-evidence rules. Parsing remains opt-in and external line counts are retained; code and saved outputs are never returned.

Jupytext, nbstripout and Papermill are detected from dependencies or their project configuration. Notebook parsing is optional for these tool detections.

JSON when piped, human-readable on a TTY. Force either with `--json` or `--human`. Use `--category test` to filter to a single category.

In `languages`, a TypeScript entry has `declarations_only: true` when every TypeScript file matching the scan is a declaration (`.d.ts`, `.d.mts`, or `.d.cts`). It is `false` if the scan found a TypeScript implementation file and omitted when TypeScript was detected without matching files, for example from `tsconfig.json`. This uses the same scan bounds and language evidence filters as detection.

JSON reports include a `manifests` array with the path, kind, and package ecosystem of every parsed manifest or lockfile. The `dependencies` array includes constraints from manifests and pinned packages from lockfiles, preserving directness and scope when the source records them. For Cargo, direct constraints come from `Cargo.toml`; pinned `Cargo.lock` entries are reported with `direct` set to `false`.

```
brief dev — /home/user/myproject

Language:        Go
Package Manager: Go Modules (go mod download)
                 Lockfile: go.sum
                 9 runtime (223 total)

Test:        go test (go test ./...)
Lint:        golangci-lint (golangci-lint run)  [.golangci.yml]
Format:      gofmt (gofmt -w .)
Docs:        pkgsite (go run golang.org/x/pkgsite/cmd/pkgsite@latest)
Build:       GoReleaser (goreleaser release --clean)  [.goreleaser.yaml]
Security:    govulncheck (govulncheck ./...)
CI:          GitHub Actions  [.github/workflows/]
Coverage:    go test -cover (go test -coverprofile=coverage.out ./...)
Dep Updates: Dependabot  [.github/dependabot.yml]

Style:       tabs (inferred)  LF
Layout:      cmd/

             OS: ubuntu-latest, macos-latest, windows-latest (CI matrix)

Resources:   README.md
Resources:   LICENSE (MIT)
Community:   CONTRIBUTING.md

Git:         branch main  71 commits
             origin: git@github.com:user/myproject.git

Lines:       9295 code  397 files (scc)

148.7ms  428 files checked  11/355 tools matched
```

Use `--verbose` to include homepage, docs, and repo links for each detected tool.

## Inspect

`brief inspect` reports the format, architecture, linked libraries, and build metadata of native objects in binaries and package archives. It accepts ELF, Mach-O, PE, zip, tar, gzip, bzip2, xz, and zstd inputs, including wheels, gems, JARs, and conda packages.

```
brief inspect build/tool
brief inspect dist/package.whl
brief inspect --json package.gem
brief inspect --markdown dist/package.whl
brief --markdown dist/package.whl
```

Passing a supported local artifact directly selects the same inspection path, so `brief dist/package.whl` works too. Archive inspection rejects more than 100,000 entries or 512 MiB of input or extracted content.

## Diff

`brief diff` runs the same detection but filters the report to only show tools, languages, and configuration relevant to files that changed. Useful for understanding what a branch or PR touches in terms of toolchain.

```
brief diff                        Compare against default branch + uncommitted
brief diff main                   Compare main to HEAD + uncommitted
brief diff v1.0.0 v2.0.0         Compare between two refs
```

With no arguments it auto-detects the default branch from `origin/HEAD`, falling back to `main` or `master`. The output lists changed files and only the toolchain entries those files relate to: if you changed a `.go` file, you'll see Go and its tools but not Python. If you changed `.golangci.yml`, you'll see golangci-lint. If you changed `go.mod`, you'll see dependency information.

Same output format as `brief` -- JSON when piped, human-readable on a TTY.

## Missing

`brief missing` checks which recommended tool categories are absent for the project's detected ecosystems. It compares what's detected against five categories every project benefits from: test, lint, format, typecheck, and docs.

```
brief missing .
brief missing --json .
```

For each gap it suggests the canonical tool for that ecosystem, with the command to run and a link to docs.

```
Detected: python

Missing recommended tooling:

  Test         No test tool configured
               Suggested: pytest (pytest)
               https://docs.pytest.org

  Lint         No lint tool configured
               Suggested: Ruff (ruff check .)
               https://docs.astral.sh/ruff/

  Format       No format tool configured
               Suggested: Black (black .)
               https://black.readthedocs.io/en/stable/
```

Tools built into the language runtime (go test, gofmt, cargo clippy, dart analyze, deno lint, etc.) are detected automatically when the language is present and won't show as missing.

## Threat model

`brief threat-model` unions the threat categories implied by all detected tools. Each tool definition carries taxonomy tags from [oss-taxonomy](https://github.com/ecosyste-ms/oss-taxonomy) that classify what it does (web framework, ORM, template engine, HTTP client, etc). A mapping table in `_threats.toml` resolves those tags to CWE/OWASP threat categories. The output is fully deterministic -- no AI, no heuristics, just lookup.

```
brief threat-model .
brief threat-model --json .
```

A Rails project produces:

```
Detected: ruby
Stack:    ActiveRecord, Bundler, GitHub Actions, RSpec, Rails, RuboCop, Ruby

  auth_bypass        Authentication Bypass  [CWE-287 A07:2021]
                     via Rails

  csrf               Cross-Site Request Forgery  [CWE-352 A01:2021]
                     via Rails

  mass_assignment    Mass Assignment  [CWE-915 A08:2021]
                     via ActiveRecord

  sql_injection      SQL Injection  [CWE-89 A03:2021]
                     via ActiveRecord

  ssti               Server-Side Template Injection  [CWE-1336 A03:2021]
                     via Rails

  xss                Cross-Site Scripting  [CWE-79 A03:2021]
                     via Rails
```

Rails carries `role:framework` + `layer:backend` which fires the backend-framework mapping (XSS, CSRF, SSRF, open redirect, path traversal, auth bypass). It also carries `function:templating` which fires XSS and SSTI, and `function:authentication` which fires auth bypass and session fixation. ActiveRecord carries `function:data-mapping` which fires SQL injection and mass assignment. Tools with no taxonomy contribute nothing, so projects using only linters and formatters get an empty threat list.

Match is conjunctive: a tool must carry all of a mapping's tags to fire it. `role:framework` + `layer:frontend` fires a different (smaller) set than `role:framework` + `layer:backend`, so React and Express don't get the same threats.

## Sinks

A "sink" in security analysis is a function where untrusted data ends up doing something dangerous -- executing a SQL query, rendering HTML, spawning a shell process, opening a file path. `brief sinks` collects these from all detected tools and outputs the combined set relevant to this project's stack, so you know what to grep for without reading every tool's documentation.

```
brief sinks .
brief sinks --json .
```

```
ActiveRecord:
  Arel.sql                 sql_injection        CWE-89
                           Marks string as safe SQL, bypassing protections
  find_by_sql              sql_injection        CWE-89
  where                    sql_injection        CWE-89
                           With string interpolation; safe with hash or parameterized array
  order                    sql_injection        CWE-89
                           Column name not parameterizable; allowlist instead

Rails:
  html_safe                xss                  CWE-79
                           Marks string as safe, bypassing ActionView output escaping
  redirect_to              open_redirect        CWE-601
                           When target is from params
  render inline:           ssti                 CWE-1336
                           Renders string as ERB template

Ruby:
  eval                     code_injection       CWE-95
  system                   command_injection    CWE-78
  Marshal.load             deserialization      CWE-502
```

Language definitions carry stdlib sinks (eval, system, pickle.loads, etc). Frameworks carry their own (html_safe, dangerouslySetInnerHTML, redirect_to). ORMs carry raw query escape hatches (find_by_sql, $queryRawUnsafe, Arel.sql). Notes indicate when only some forms of a method are dangerous.

The sink data covers 17 languages, 28 web frameworks, 17 ORMs, 15 HTTP clients, 13 template engines, 10 auth libraries, and more. The knowledge base carries over 700 sinks total.

## Outline

`brief outline` produces a token-friendly summary of a codebase for handing to an LLM. It packs the source tree into a single markdown document: a directory tree followed by each file's content, with function and method bodies stripped so only signatures, types, comments and imports remain. The result is typically a quarter the size of the raw source while keeping enough structure for a model to reason about the code. Files in unsupported languages are included verbatim. Body stripping uses tree-sitter via [git-pkgs/outline](https://github.com/git-pkgs/outline) and currently covers 35 languages.

```
brief outline .
brief outline -xml .
brief outline -full .                          Keep full bodies
brief outline -ignore "docs/,*.md" .
brief outline github.com/git-pkgs/gitignore
```

`.gitignore` is honoured at every level along with a built-in skip list (vendored deps, build output, lockfiles). Binary files and files over 1MB are listed in the tree but omitted from the body; tune with `-max-file-size` and `-max-files`.

## Enrichment

`brief enrich` runs the same scan, then fetches metadata from external APIs about the project itself: what packages it publishes, their download counts and dependents, runtime end-of-life status, and OpenSSF Scorecard.

```
brief enrich .
brief enrich --json .
brief enrich --verbose .
```

Data sources: [ecosyste.ms](https://ecosyste.ms) for published package metadata, [endoflife.date](https://endoflife.date) for runtime lifecycle, [OpenSSF Scorecard](https://securityscorecards.dev) for repo security.

## Resources

README selection prefers bare `README` and standard text formats such as Markdown and reStructuredText before the wildcard fallback. HTML and other README variants remain detectable through that fallback.

Alongside the toolchain, brief picks up the conventional documents that describe how a project is run. README, changelog, roadmap, and license (with detected SPDX identifier) are reported at the top level. Everything else is grouped: legal covers copyright, NOTICE, DCO, and CLA files; community covers accessibility statements, contributing guides, code of conduct, support, governance, maintainers, authors, CODEOWNERS, and DEI statements; security covers the security policy, threat model, and audit reports; metadata covers machine-readable files like FUNDING, CITATION.cff, publiccode.yml, codemeta.json, and .zenodo.json; agents covers AI coding tool instruction files including AGENTS.md, CLAUDE.md, GEMINI.md, .cursorrules, .windsurfrules, .github/copilot-instructions.md, .aider.conf.yml, .clinerules, .rules, .junie/guidelines.md, replit.md, .continuerules, .augment-guidelines, and .roorules.

Matching is case-insensitive and checks the repo root first, then each resource's configured directories, usually `docs/`, `.github/`, and `.gitlab/`. Accessibility documents are checked in the root, `.github/`, `docs/`, and `.gitlab/`, in that order, and reported as `resources.community.accessibility`. Supported names are `ACCESSIBILITY`, `ACCESSIBILITY.md`, `ACCESSIBILITY.txt`, `ACCESSIBILITY.rst`, and `ACCESSIBILITY.adoc`. Paths in the output are repo-relative, so a funding file found under `.github/` is reported as `.github/FUNDING.yml` rather than just the basename. In JSON the groups appear as nested objects under `resources.legal`, `resources.community`, `resources.security`, `resources.metadata`, and `resources.agents`.

Issue and pull request templates are reported under `resources.templates` so that contributors and coding agents can find and follow them. Unlike the single-path resources above this is a list: every template file found is included, split into `issue` and `pull_request` arrays plus a `config` path for the issue chooser. Detection covers the locations recognised by GitHub, GitLab, Gitea, and Forgejo, which means the repo root, `docs/`, `.github/`, `.gitea/`, `.forgejo/`, and `.gitlab/`, in both single-file form (`PULL_REQUEST_TEMPLATE.md`, `issue_template.md`) and directory form (`ISSUE_TEMPLATE/`, `PULL_REQUEST_TEMPLATE/`, GitLab's `issue_templates/` and `merge_request_templates/`). Merge request templates are reported under `pull_request` rather than getting their own field.

When the citation file is a `CITATION.cff`, `resources.citation` also contains its title, authors, release, identifiers, and preferred citation. The existing `resources.metadata.citation` path is preserved. Human and Markdown output include a short citation summary; `--verbose` adds affiliations, repository URLs, licenses, keywords, and the abstract. Licenses declared in CFF are reported separately from the detected repository license.

Citation discovery checks the repository root before `inst/`, the conventional R package location. An R-format `inst/CITATION` is reported by path under `resources.metadata.citation`.

When the citation file is `CITATION.bib`, `resources.bibtex` lists its entries with type, key, title, authors, year, DOI, URL, version, journal or booktitle, publisher, volume, number, pages, eprint and source line. A `CITATION`, `CITATION.md` or `CITATION.txt` file is reported the same way when it contains a BibTeX entry. BibTeX entries in the README, whether in fenced code blocks, reStructuredText code directives or plain text, are reported in `resources.readme_bibtex`. Values are converted from TeX to plain Unicode, and author names are split into given names, particle, family names and suffix using BibTeX's rules, with braced organisation names reported as `name`. Malformed entries produce diagnostics with line and column and the rest of the file is still read. Human and Markdown output show the first entry of each source; `--verbose` lists every entry.

When a project contains `codemeta.json`, `resources.codemeta` contains its name, description, software version, repository, licenses, keywords, programming languages, authors, CodeMeta context version, and validation diagnostics. The existing `resources.metadata.codemeta` path is preserved. Human and Markdown output show a short summary; `--verbose` adds the remaining extracted fields.

Parsing and validation have separate statuses, so older CFF versions and invalid metadata can still provide useful fields. Diagnostics include field paths and source positions where available. Unreadable files, malformed YAML, and files over the 1 MiB limit produce citation diagnostics without failing the scan. JSON retains the projected metadata and all diagnostics; human and Markdown summaries limit long values and lists.

## Agent skills

Separately from resources, brief reports agent skills the project provides. These are packaged instructions an AI coding agent can load on demand, not guidance on how to work on this codebase. Detection currently covers Anthropic's `SKILL.md` convention: a `SKILL.md` file with YAML frontmatter under `skills/<name>/` or `.claude/skills/<name>/`. Each skill is listed with its name and description from the frontmatter (falling back to the directory name) and the path to its `SKILL.md`. In JSON they appear under `skills` with a `format` field set to `claude` so other skill formats can be added later without changing the shape.

<!-- brief:tools:start (generated by: brief list -readme tools) -->
## What it detects

Language ecosystems and development tools across multiple categories.

**Languages:** Ada, C, C#, C++, COBOL, Clojure, Common Lisp, Crystal, D, Dart, Deno, Elixir, Elm, Emacs Lisp, Erlang, F#, Fortran, GDScript, Gleam, Go, Groovy, Haskell, Haxe, Java, JavaScript, Julia, Kotlin, Lua, Mojo, Nim, Nix, OCaml, Objective-C, Octave, Odin, PHP, Perl, Prolog, Python, R, Racket, Roc, Ruby, Rust, Scala, Scheme, Solidity, Swift, Tcl, TypeScript, V, VHDL, Verilog, Zig.

**Package Managers:** APM, Alire, Bun, Bundler, Cabal, Cargo, CocoaPods, Composer, Conan, Conda, DUB, Deno Modules, Flit, Gleam Packages, Go Modules, Gradle, Hatch, Haxelib, Jsonnet Bundler, LuaRocks, Maven, Mill, Mint, Mix, Nix Flakes, NuGet, Octave Pkg, PDM, Pipenv, Pkg, Poetry, Quicklisp, RubyGems, Scala CLI, Shards, Stack, Swift Package Manager, Yarn, cpanm, dotnet CLI, elm, fpm, npm, opam, pip, pnpm, pub, rebar3, renv, sbt, setuptools, uv, vcpkg.

**Test:** ASV, AVA, Alcotest, Artillery, Bats, BenchmarkTools.jl, Bruno, Catch2, Cucumber, Cypress, EUnit, ExUnit, Gatling, Ginkgo, Google Test, Hspec, Hurl, JUnit, Jasmine, Jest, Kotest, Lighthouse CI, Locust, MSW, MUnit, Minitest, Mocha, Newman, PHPUnit, Pest, Playwright, REST Client, RSpec, ScalaCheck, ScalaTest, Selenium, Testify, Testing Library, Vitest, Weaver, XCTest, axe-core, benchmark-ips, cargo test, clojure.test, criterion, crystal spec, dart test, deno test, dotnet test, gleam test, go test, hyperfine, k6, kotlin.test, nf-test, pytest, pytest-benchmark, specs2, tape, testament, testthat, tinytest, tox, utest, vdiffr, zig test.

**Lint:** Ameba, Biome, Checkstyle, Clippy, Credo, ESLint, Flake8, Fortitude, HLint, Husky, Lefthook, Overcommit, PHP_CodeSniffer, PMD, Pylint, Revive, Roslyn Analyzers, RuboCop, Ruff, Scalafix, Scapegoat, ShellCheck, SpotBugs, Stylelint, SwiftLint, Vale, WartRemover, actionlint, clang-tidy, clj-kondo, commitlint, cspell, dart analyze, deno lint, detekt, elvis, golangci-lint, hadolint, lintr, markdownlint, oxlint, pre-commit, typos.

**Format:** Black, JuliaFormatter, Jupytext, Ormolu, PHP CS Fixer, Prettier, Runic, Spotless, StandardRB, SwiftFormat, clang-format, cljfmt, crystal tool format, dart format, deno fmt, dotnet format, dprint, erlfmt, gleam format, gofmt, google-java-format, isort, ktlint, mix format, nbstripout, nimpretty, ocamlformat, rustfmt, scalafmt, styler, yapf, zig fmt.

**Typecheck:** Dialyxir, Dialyzer, Flow, PHPStan, Pyright, Sorbet, Steep, mypy, tsc.

**Docs:** Docsify, Documenter.jl, Docusaurus, Dokka, Doxygen, ExDoc, Hugo, Javadoc, Jekyll, MkDocs, MultiQC, MyST-Parser, Nextra, Quarto, R Markdown, Read the Docs, Redoc, Sphinx, Starlight, Storybook, Swagger UI, TypeDoc, VitePress, Yard, Zensical, cargo doc, dart doc, deno doc, knitr, mdBook, phpDocumentor, pkgdown, pkgsite, roxygen2.

**Build:** Actix Web, AdonisJS, Angular, Arch Linux Packaging, Astro, Autotools, Axum, Babashka, BitBake, Bloop, CMake, Conda Build, Debian Packaging, Django, Dune, Echo, Electron, Eleventy, Ember.js, Express, FastAPI, Fastify, Fiber, Flask, Flutter, Foundry, FreeBSD pkg, Gatsby, Gin, GoReleaser, Hardhat, Hono, Invoke, Just, Koa, Laravel, Less, Mage, Make, Meson, Meteor, NestJS, Next.js, Nextflow, Nuxt, Papermill, Parcel, Phoenix, PostCSS, Qwik, Rails, Rake, React Native, Remix, Rocket, Rollup, Rspack, SWC, Sass, Sinatra, Snakemake, Spin, Spring Boot, Svelte, SvelteKit, Symfony, Task, Tauri, Vite, Vue, Webpack, cibuildwheel, cross, esbuild, nf-core, targets, tsup.

**Native Ext:** Maturin, Neon, Rustler, cc, cffi, elixir_make, meson-python, mkmf, nanobind, napi-rs, node-gyp, phpize, pybind11, rb-sys, scikit-build-core, setuptools Extension, setuptools-rust.

**Library:** Akka, Akka HTTP, Apache Flink, Apache Pekko, Apache Pekko HTTP, Apache Spark, Authlib, Busboy, CarrierWave, Cats Effect, Celery, Chi, Circe, Devise, Doobie, EJS, Fabric, Faraday, Finagle, Finatra, Formidable, FreeMarker, Gson, Guzzle, HTTParty, Haml, Handlebars, JDOM, Jackson, Jinja2, Kafka Streams, Laravel Sanctum, Liquid, Magnus, Mako, Monix, Multer, Mustache, Newtonsoft.Json, NextAuth.js, Nokogiri, Nunjucks, OkHttp, OmniAuth, Ox, PHP LDAP, Passport, Play, Pug, PyCryptodome, PyJWT, PyMoDAQ, PyYAML, Quill, React, RestClient, Resty, ShellJS, Shrine, Slick, Slim, SnakeYAML, SolidJS, Spring Security, Tailwind CSS, Tapir, Tera, Thymeleaf, Twig, UnoCSS, Velocity, XStream, ZIO, ZIO HTTP, aiohttp, axios, bcrypt, bcrypt-ruby, cross-spawn, crypto-js, cryptography, defusedxml, dom4j, execa, fast-xml-parser, fs2, golang-jwt, got, http4s, httpx, js-yaml, jsonwebtoken, ldap3, ldapjs, lxml, net-ldap, node-fetch, python-jose, python-multipart, requests, reqwest, ruamel.yaml, ruby-jwt, sh, undici, urllib3, xml2js.

**Codegen:** Buf, GraphQL Code Generator, OpenAPI, Protobuf, Thrift, Wire, ent, gRPC, mockgen, sqlc.

**Database:** ActiveRecord, Alembic, Atlas, Dbmate, Diesel, Drizzle, Ecto, Flyway, GORM, Goose, Knex.js, Liquibase, MikroORM, Mongoose, Peewee, Prisma, SQLAlchemy, SQLite, Sequel, Sequelize, Tortoise ORM, TypeORM, pgx, sqlx.

**Security:** Bandit, Brakeman, Checkov, CodeQL, Dependency Review Action, Gitleaks, Grype, Harden-Runner, OWASP Dependency-Check, OpenSSF Scorecard, Qodana, SOPS, Secretlint, Semgrep, Snyk, SonarQube, Syft, Trivy, TruffleHog, bundler-audit, cargo-audit, cargo-deny, detect-secrets, ggshield, govulncheck, npm audit, osv-scanner, pip-audit, zizmor.

**CI:** Azure Pipelines, Buildkite, CircleCI, Cloudflare Workers, Dagger, Depot, Drone, Earthly, Fly.io, GitHub Actions, GitLab CI, Jenkins, Netlify, Render, Travis CI, Vercel.

**Container:** Cloud Native Buildpacks, Dev Container, Docker, Docker Compose, Podman.

**Infra:** AWS CDK, Ansible, Argo CD, Chef, CloudFormation, DVC, Dockstore, Flux, Helm, Helmfile, Kubernetes, Kustomize, OpenTofu, Packer, Pulumi, Puppet, Serverless Framework, Terraform, Vagrant.

**Monorepo:** Bazel, Buck, Cargo workspaces, Go workspace, Lerna, Moon, Nx, Pants, Rush, Turborepo, Yarn workspaces, pnpm workspaces.

**Environment:** Devbox, Flipper, JetBrains IDE, Jupyter, LaunchDarkly, Mise, Pixi, Unleash, VS Code, Volta, asdf, direnv, dotenv, pyenv.

**i18n:** Crowdin, Fluent, FormatJS, Lingui, Rails i18n, Transifex, gettext, i18next, vue-i18n.

**Release:** Changesets, cargo-release, conventional-changelog, git-cliff, np, release-please, semantic-release, standard-version, twine.

**Coverage:** Codecov, Coveralls, Excoveralls, JaCoCo, Sentry, SimpleCov, c8, cargo-tarpaulin, coverage.py, covr, go test -cover, nyc.

**Dep Updates:** Dependabot, Git Submodules, Renovate, Scala Steward.

Run `brief list tools` for the full list.
<!-- brief:tools:end -->

## How it works

Detection rules are data, not code. Each tool is defined in a TOML file under `knowledge/`, organized by ecosystem. Adding a new tool is a single TOML file with no Go code changes.

```toml
[tool]
name = "RSpec"
category = "test"
default = true
homepage = "https://rspec.info"
description = "BDD testing framework for Ruby"

[detect]
files = ["spec/", ".rspec"]
dependencies = ["rspec", "rspec-core"]

[commands]
run = "bundle exec rspec"
alternatives = ["rake spec", "rspec"]

[config]
files = [".rspec", "spec/spec_helper.rb"]

[taxonomy]
role = ["testing-framework"]
function = ["testing"]

[[security.sinks]]
symbol = "let!"
threat = "dos"
cwe = "CWE-400"
note = "Example only; RSpec doesn't actually have security sinks"
```

The `default = true` flag marks a tool as the canonical choice for its category in that ecosystem. The `brief missing` command uses this to suggest the right tool when a category is absent.

Tool definitions can carry two optional sections. `[taxonomy]` classifies what the tool does using terms from [oss-taxonomy](https://github.com/ecosyste-ms/oss-taxonomy): `role` (framework, library, linter), `function` (api-development, templating, data-mapping), `layer` (backend, frontend, data-layer), `domain` (web-development, blockchain). These tags pass through to the JSON output and drive the `threat-model` command. `[[security.sinks]]` lists known dangerous methods with their CWE references, used by the `sinks` command. Both are optional and populated incrementally.

Detection uses five primitives: file/directory presence, dependency names from parsed manifests, file content matching, structured key existence (JSON/TOML), and ecosystem filtering to prevent cross-language false positives.

## Library usage

```sh
go get github.com/git-pkgs/brief
```

The detection engine, knowledge base, and reporters are separate Go packages. Import them directly instead of shelling out to the binary:

```go
import (
    "github.com/git-pkgs/brief"
    "github.com/git-pkgs/brief/kb"
    "github.com/git-pkgs/brief/detect"
    "github.com/git-pkgs/brief/report"
)

knowledgeBase, _ := kb.Load(brief.KnowledgeFS)
engine := detect.New(knowledgeBase, "/path/to/project")
r, _ := engine.Run()
report.JSON(os.Stdout, r)
```

Use `detect.NewFS(knowledgeBase, fsys)` to scan an `fs.FS` snapshot without a checkout. It reads paths relative to `.` and uses `.` as the report path. The same detection rules and scan bounds apply. Snapshot reports omit Git metadata, initialized submodules, and external line counts; `TrackedOnly` returns an error. Use `fs.Sub` to scan a subdirectory.

## Contributing

Adding a new tool: create a TOML file in the appropriate ecosystem directory under `knowledge/`, add test fixtures in `testdata/`, run `go test ./...`.

Adding a new ecosystem: create a directory under `knowledge/`, add `language.toml` plus at least a package manager, test framework, and linter.

See [CONTRIBUTING.md](CONTRIBUTING.md) for detection primitives and category definitions.

## License

[MIT](LICENSE).
