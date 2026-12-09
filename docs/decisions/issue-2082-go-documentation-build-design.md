# Go documentation build

The Go cutover branch builds its public documentation with Hugo and Go doc.
GitHub Pages and Read the Docs serve the supported Python release until #1804.
Issue #1803 owns the later guide changes.

## Components and interfaces

| Owner | Interface | Purpose |
| --- | --- | --- |
| Documentation makefile | `make -C docs docs-local`, `docs-links`, and `docs` | Build and check the site. Select the host base URL. |
| Hugo site | `docs/site/hugo.toml`, layouts, and public Markdown | Render the curated tree to HTML. Keep the existing page paths and public assets. |
| Go reference build | `go doc` and the consumer API in `implementations/architecture.json` | Read package comments and declared symbols. Map the source packages to stable topics. |
| Repository governance | `policycheck --tool public-docs` and the existing documentation checks | Check the source boundary, redirects, search, assets, and output routes. |
| Documentation link check | `policycheck --tool public-docs` and `public-docs-links` | Check local targets and fragments offline. Check external links in the network lane. |
| Prose checks | The pinned Vale, DocTools, and ste-cli tools | Check public Markdown in the native build. Check changed repository prose in canonical verification. |
| Host adapters | GitHub Pages and Read the Docs build configurations | Use the same checked HTML output. Gate all publication on the cutover. |

Hugo provides a maintained Markdown renderer and static site layouts.
The layouts use relative links so the same pages work under a host prefix.
The build preserves the twelve entries in `docs/public/redirects.json`.
It keeps the existing page routes, including `api/index.html` and `search.html`.
The generated Go index and topic pages retain useful symbol links.
Keep linked page fragments that still apply to the page content.

The Go command reads source for implemented consumer packages.
It uses the Linux amd64 context in the architecture model.
The renderer receives text and escapes it.
The package selection excludes internal packages, test files, and dependency source.
Topic routes do not depend on the Go module path.
This lets the runtime owner supply its own source at cutover.

## Build contract

`make -C docs docs-local` checks the sources, builds the site, and checks the output.
It writes the verified site to `docs/_build/html`.
`make -C docs docs-links` uses the same builder and also checks external links.
`make -C docs docs` runs the same two steps.

The builder checks links in its own output directory while it holds the build lock.
It moves the output to the final path after all requested checks pass.
Nox calls these targets and keeps the existing changed-prose and Python example checks.
The targets need the repository's supported Go toolchain and reviewed local tools.
They do not start Python, uv, or Nox.

Build in a fresh directory beneath `docs/_build`.
Keep generated files and tool caches out of `docs/public`.
Fail if the source guard or either output check fails.
Make the checked HTML available at its final path only after these checks.
Default to the existing GitHub Pages base URL.
Use relative links so the same output works under the Read the Docs version path.

Convert the supported MyST directives and reStructuredText pages to Markdown.
Keep the YAML example from its public asset and keep the guide's text and anchors.
Use `docs/public/redirects.json` as the only maintained redirect map.
Keep each current page at its existing `.html` address, including section indexes.
Keep the published CLI and first-scenario heading IDs alongside their explicit anchors.

Render a search page and a search index from the same public page inventory.
Keep `genindex.html` and `py-modindex.html` as routes to the current indexes.

Reuse the native source checks in `governance/docs_sources.go`.
Validate the new search index and sitemap in `governance/docs_output.go`.
Compare the expected and actual output in both directions.
Bind emitted asset bytes to the curated sources through `governance/docs_assets.go`.
Maintain the existing Sphinx check data for compatibility with its historical fixtures.
Point both positioning checks to the active Hugo site identity.

## Go reference selection

Join the consumer package paths in `implementations/architecture.json` with its implemented package directories.
Use the Go module's checked local root and the declared Linux amd64 context.
A missing planned package is omitted.
A public helper for running provider contract tests is omitted from the site.
A package marked implemented that cannot supply a selected declaration is a build error.

Run Go doc with exact case and the selected local package and symbol as separate arguments.
Do not pass flags for private symbols, executable examples or declaration bodies.

Check the package directory and source files before Go doc opens them.
Keep them within the local module. Refuse symbolic links and special files.
Disable the Go workspace, module downloads and toolchain downloads during extraction.
Read package directories without using the Go index cache.

Go doc can show exported members as part of a selected type.
Only selected declarations receive individual reference entries.

Use the model owner, relative package path and symbol for stable anchors.
An import path can change when a package moves to the runtime repository.

The topic owns the page path. The model owns package and symbol selection.
Group base, contract, backend and conformance packages on the contracts page.
Group SDL packages on the SDL and SDL semantics pages.
Group processor packages on the processor and processor semantics pages.

Group runtime packages on the runtime page.
Keep the CLI, HTTP and MCP topics at their existing paths.
Link a transport topic to the owning contract or entry point when it has no separate consumer API package.
Keep transport advice separate from exported Go declarations.

Use escaped text for tool output, with generated heading anchors for navigation.
Send the extracted comment paragraphs through the pinned STE check.

## Admission and host contract

Extend the existing tool admission path for the Hugo release archives.
Use `devtool` and the lock to verify selected archive and installed file digests.
Reuse the locked Vale, DocTools and STE versions.

Admit the multi-file DocTools bundle only in its documentation tool path.
Its Git archive starts with a PAX comment that records the source commit.
The archive reader accepts this comment once, before any file entries.
The installed `tools/ste-lint.sh` path identifies the verified package root.
Read its configuration and rules, and invoke the locked STE binary directly.

Keep the existing root community pages in the Vale check.
Keep the existing changed-prose path selection in the canonical verification job.
Keep the existing generic-tools bootstrap set.
GitHub CI provisions Go through the ADR-106 bootstrap profile before it runs Make.
The build takes the admitted toolchain from `PATH`.
Issue #1804 owns Go provisioning on Read the Docs when it enables publication.

Each Go API page shows the Git revision and the version from the Release Please manifest.
The page identifies the build as unpublished and indicates local changes when present.
The Python guides link to the Python release that they describe.

Hugo reads only staged public inputs and trusted templates.
Deny remote fetches, external processes, inline shortcodes and unsafe Markdown.
The build stages only regular public inputs.
No template accepts an arbitrary file path from a page.

Both link lanes use the same HTML inventory code.
The local check validates output paths and fragment targets without network access.
The external check separates HTTP and HTTPS destinations from local paths.
Keep the existing exclusion for GitHub links to this repository.

The HTTP client has no proxy or credentials.
It limits the time, count and size of requests and redirects.
At each hop, reject unsafe URL forms and resolve endpoints before connecting.
Refuse private, local or special-purpose addresses and dial only a checked address.
Lychee's URI exclusion checks do not enforce this boundary at the connection.

The cutover build has no authority to deploy to either host.
On the current release line, the existing Sphinx workflow continues to deploy from `main`.
The Go workflow builds on pull requests and dispatch without a Pages upload.
Read the Docs cancels the Go build before publication with exit code 183.
Issue #1804 makes the explicit change that permits both hosts to publish the checked Go output.

## Data flow and trust boundaries

```mermaid
flowchart LR
    subgraph Checkout["Repository checkout"]
        Prose["Public Markdown and assets"]
        Routes["Redirect map"]
        Model["Consumer API model"]
        Source["Go declarations and comments"]
        Lock["Tool artifact lock"]
    end
    subgraph Build["Read-only build job"]
        Policy["Documentation policy checks"]
        Install["Verified tool installer"]
        Extract["Go doc"]
        Render["Hugo"]
        Check["Output and link checks"]
        Site[("Checked static files")]
    end
    Releases["Reviewed release origins"]
    Host["Existing documentation host"]
    Prose -->|curated files| Policy
    Routes -->|old and new routes| Policy
    Model -->|public paths and symbols| Extract
    Source -->|checked source files| Extract
    Lock -->|asset identities| Install
    Releases -->|locked tools| Install
    Install -->|verified runner tools| Render
    Policy -->|admitted content and redirects| Render
    Extract -->|reference text| Render
    Render -->|HTML and public assets| Check
    Check -->|checked site| Site
    Site -->|release artifact after cutover| Host
```

| Threat | Control | Check |
| --- | --- | --- |
| A document reads a private checkout file | The source guard checks paths before rendering. Hugo mounts curated content and disables remote access and executable extensions. | Refuse an escaped include, a symbolic link, and an unsafe redirect. |
| The reference exposes private symbols or runs package code | Select implemented paths and symbols from the consumer model. Go doc reads declarations and comments. | Rebuild after a comment edit. Check that internal and test declarations are absent. |
| Invalid output enters a host artifact | Build into a clean directory. Check all routes and redirects before upload. | Check missing pages, extra files, broken fragments, and stale files. |
| An external link sends a request to a private network | The link job uses bounded checks and refuses private destinations. The job has read-only privileges. | Check direct and redirected private targets. |
| Pull request content reaches the live site | GitHub Pages grants write access only to its deploy job. The two host adapters keep Go publication disabled until #1804. | Check pull request, branch, dispatch, and release conditions. |
| A changed binary or archive enters the build | The artifact lock binds the reviewed archives and installed tools. | Refuse a changed digest. |

## Policy and architecture

The documentation guard keeps the existing redirect contract and source root.
It checks the native renderer's output format in the same governance package.
The Python example and prose checks stay in the canonical verification graph during the port.
The Nox documentation sessions call the same build entry point.

ADR-014 continues to own the Python verification graph until cutover.
ADR-106 governs tool admission. ADR-124 governs the Go package model.
The site build uses the existing tooling packages and adds no Go package boundary.
The architecture model remains the source of the consumer package selection.
The existing release policy keeps the release identity and publication decision.

## Acceptance evidence

Run `make -C docs docs` with Go and the locked tools available and Python absent.
It renders the site and runs the public documentation checks.
The Nox sessions also run the existing Python example and changed-prose checks.
Nox calls the native make targets for the site build and link checks.

Edit a comment on an implemented consumer symbol in a test fixture.
Rebuild through the same command and find the changed comment at its symbol anchor.
The output contains the declaration and its package path.
Private declarations, test declarations, and planned packages are absent.
Changing the checkout root of the reference source preserves its topic routes.

The [successful Pages deployment](https://github.com/OpenRAE/rae/actions/runs/43673933957/job/132690806644)
used Python release commit `a60375efead19f927a23450db669205beca8e0d8`.
The live search index gives 31 page names, which match that commit's public sources.
Add the twelve redirect sources and the three generated index routes to this comparison.
The branch at `377f9a5c3f21e6cf6d0145cdea5d68d82c3e51de` adds HTTP and MCP pages.
Check both inventories against the output.
Follow local links, fragments and redirects under `/rae/`, including the section indexes.

Check the output for files and search records that have no public source.
Check the public guides and API pages with Vale and the shared STE tool.
Convert public reStructuredText pages to Markdown so Vale needs no Docutils.
Use the style guide and ASD-STE100 Issue 9 to review the meaning of the rendered text.
Use the verified base revision for the canonical changed-prose check.
Require the existing CI and SonarCloud checks to pass on the delivery revision.

On the current Python release line, `main` keeps its existing Python build and release trigger.
The cutover branch validates Go output without a Pages upload.
A pull request or branch dispatch does not enable that upload.
Before #1804 authorizes publication, Read the Docs cancels Go branch and preview builds.
The Python version remains available through its existing configuration.
