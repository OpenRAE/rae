# Development container

The repository ships an optional connected development container.
It has the locked Go toolchain, the verified CLI tools, and the Git hook.
The bootstrap workflow exercises an x86_64 Docker build and repeated lifecycle setup.
Each start route below is labelled verified or unverified.
The verified entry points section records the host, the client versions, and the results.

The container is optional. Native setup, described in
[Contribute to OpenRAE](../../CONTRIBUTING.md), stays fully supported.

## Verification scope

Each pull request into `dev` runs native bootstrap qualification, unless it changes only release bookkeeping files.
A pull request whose base changes to `dev` also runs it.
The optional development-image job runs only through `workflow_dispatch`.
It is not a pull-request gate.

The image check builds a clean image and repeats setup to check safe reuse.
It checks tools, hooks, both Go modules, and the targeted development-container tests.
The canonical CI workflow owns repository-wide policy, lint, tests, and security checks.
The image job does not repeat that full suite.
Pinned artifacts, non-root execution, and credential restrictions still apply.

GitHub path filters and the job event condition select when this work runs.
Their syntax is defined in the [GitHub workflow reference](https://docs.github.com/en/actions/reference/workflows-and-actions/workflow-syntax).

## Open the repository in the container

Pick one:

- **Dev Containers CLI (verified with the earlier image):** `devcontainer up --workspace-folder .`,
  then `devcontainer exec --workspace-folder . bash`.
- **Docker without a dev-container client (verified):** see the section on
  running Docker or Podman directly.
- **VS Code (unverified):** install the Dev Containers extension, open the
  repository, and choose **Reopen in Container**. The extension reads the same
  `devcontainer.json`, and its interpreter and formatter paths resolve inside
  the built container. Nobody has exercised the editor route itself.
- **GitHub Codespaces (unverified):** on the repository page choose **Code**,
  then **Codespaces**, then **Create codespace**. The configuration asks for a
  4-core, 16 GB machine.

The first open builds the image and runs the repository setup.
Setup gets the locked Go toolchain first. It then prints each step and finishes with `Ready.`:

1. resolves the reviewed container profile for the platform;
2. verifies the locked Go toolchain against the artifact lock;
3. verifies the locked Go modules;
4. downloads, verifies, and runs Conftest, Gitleaks, OSV-Scanner, and Vale;
5. installs the file-hygiene and secrets commit hook.

Reopening the container runs nothing again. Rebuilding it reruns setup against
the cache volume; duration depends on the host and available inputs. If setup fails, the message names the step
and the reason, and the container stays usable for investigation.

## Start working

Every terminal has `go`, `goverify` and `gitleaks` on its path.
It also has `git`, `gh`, `ssh`, `gpg`, `make`, `jq`, `less`, and `nano`.

```shell
make go-verify-changed GO_LOCAL_TRUST=-trusted-checkout
go -C implementations/go test ./sdl -run Example -count=1
```

Select the package or test that covers your change.
Full test, fuzz, and completion suites run in CI/CD.
Historical verification results below describe their recorded revision only.

Committing runs file-scoped hygiene and secrets checks, as on a native setup.
There is no configured pre-push hook. CI/CD runs the full validation and test
suites before merge.

## Git, signing, and GitHub

Ordinary Git use works in the verified routes. Reading history, staging files
and committing all run against the mounted checkout.

- **Dev Containers CLI and plain Docker (plain Docker verified):** the container carries no
  Git identity of its own. Set `user.name` and `user.email` in the checkout
  before you commit, or let your client supply them.
- **VS Code (unverified):** the extension is documented to copy your Git
  identity into the container and to forward your SSH agent, credential helper
  and GPG agent. This repository has not exercised that path, so treat signing
  and SSH remotes as untested here.
- **Codespaces (unverified):** Codespaces is documented to authenticate Git and
  sign commits itself. This repository has not exercised that path.
- **GitHub CLI:** run `gh auth login` once. The container stores no token.

No authentication or signing matrix is claimed. The verified routes record only
what they observed.

## Supported platforms

The container is a **Linux x86_64 (`linux/amd64`)** image, qualified by a clean
native build in a manually dispatched CI job. Every build stage pins the reviewed
`linux/amd64` base manifest, so any client builds the same image.

Native arm64 support and client/emulation behavior are not newly qualified by
this change. A native arm64 variant needs a reviewed image/interpreter tuple
and actual build/setup tests, **not** an immutable-package-snapshot service.
The current image remains linux/amd64. Native arm64, client emulation,
Codespaces and rootless Podman stay unverified until a run is recorded.

## Verified entry points

This section records what ran on one host on the stated day.
It is not a support matrix, and it does not qualify another client or platform.

- Source revision `e97d8770e2`, on 2026-12-25.
- Host: Ubuntu 26.04.1 LTS, `x86_64`, kernel 7.0.0-48.
- Container runtime: Docker 29.1.3. Client: none. The run used `docker build` and `docker run`.

| Check | Result |
| --- | --- |
| Setup, run two times | Each run finished and installed the Git hooks. |
| Tools | Go 1.27.5, Gitleaks 8.30.1, Git 2.43.0 and GitHub CLI 2.45.0 are present. |
| Product build | Both product binaries were built. |
| Hooks | A clean commit was accepted. A commit with trailing whitespace was refused. |
| `make go-verify-changed` | Passed for a small text change. |
| `go test ./sdl` | Passed. |
| Proof preflight | Refused. Bubblewrap, Fontconfig, fonts and Isabelle are absent. |
| Dev Containers CLI, VS Code, Codespaces, rootless Podman | Not exercised with this image. |

### Earlier Python environment

These results record the container before the Go cutover.
They do not describe the current tools.

- Source revision `803257b2`.
- Host: Ubuntu 24.04.4 LTS, `x86_64`, kernel 6.8.0-117.
- Container runtime: Docker 29.5.0. Client: Dev Containers CLI 0.89.0.

| Route | Result |
| --- | --- |
| `devcontainer up`, then `devcontainer exec` | Setup printed the five steps and finished `Ready. Git hooks: installed.` |
| `docker build` and `docker run`, as shown below | Setup finished `Ready. Git hooks: installed.` |
| VS Code, Codespaces, Apple Silicon emulation, rootless Podman | Not exercised. The host had no editor client, no display and no Podman. |

Inside the container the checkout was writable and owned by `raes` at uid 1000.
`uv`, `python`, `nox`, `pre-commit`, `ruff`, `git`, `gh`, `ssh`, `gpg`, `make`,
`jq`, `less` and `nano` were all on the path. The run recorded Python 3.14.7,
uv 0.13.4, ruff 0.15.9, nox 2026.4.10, git 2.43.0 and gh 2.45.0. It also
recorded Conftest 0.68.0, Gitleaks 8.30.1, OSV-Scanner 2.4.0 and Vale 3.15.2.
The interpreter and formatter paths that `devcontainer.json` gives an editor
all resolved.

A clean commit passed the installed hook. A commit that broke file hygiene was
repaired by the hook and stopped, as it does natively. The container held no
Docker or Podman client, no daemon socket and no `sudo`.

`nox -s verify-changed` ran in the container against a documentation change and
passed every selected lane in about seven minutes. That included the policy,
lint, contracts, test and docs lanes. Starting the container a second time ran
no setup steps again, as this page describes.

## What is in the image

- Ubuntu 24.04, pinned by its `linux/amd64` manifest digest.
- Native packages from the base image's signed Ubuntu repositories, authenticated
  by the Ubuntu archive keyring: `bash-completion`, `ca-certificates`, `coreutils`, `curl`, `gh`,
  `git`, `gnupg`, `jq`, `less`, `make`, `nano`, `openssh-client`, and `procps`.
- A non-root `raes` account with no `sudo`.

The image contains no checkout, credentials, tokens, SSH material, or payload cache.
The verified installers of the repository download Go and the CLI tools into the cache volume.
`GOTOOLCHAIN=local` stops Go from downloading a toolchain that the lock did not admit.

The artifact lock owns the base digest and verified bootstrap payloads.
`.devcontainer/Dockerfile` owns native packages, account setup and environment;
`devcontainer.json` owns the client configuration. Focused checks keep the
locked platform/digest, non-root user and restricted runtime boundary. They do
not duplicate the whole Dockerfile as a policy language. Signed moving native
repositories mean image rebuilds are not byte-reproducible.

## Caches and rebuilds

The cache volume at `/home/raes/.cache` holds the Go toolchain, the Go caches, and the verified
clients. It survives container rebuilds. The cache is never trusted.
Every setup re-verifies each cached archive against the lock.
It downloads missing or altered inputs.
It installs replacement clients only when every step succeeds.

To repeat setup at any time, run:

```shell
bash .devcontainer/setup.sh
```

<a id="use-docker-or-podman-without-a-dev-container-client"></a>

## Use a container engine without a development client

From the repository root:

```shell
docker build --tag raes-development .devcontainer
docker run --rm -it --volume "$PWD:/workspaces/rae" --workdir /workspaces/rae \
  --volume raes-development-cache:/home/raes/.cache raes-development
```

Then, inside the container, run setup once:

```shell
bash .devcontainer/setup.sh
```

Plain Docker does not remap user IDs, so the checkout must be owned by uid 1000.
The Docker route above is verified. Rootless Podman is unverified: add
`--userns=keep-id:uid=1000,gid=1000` to `podman run` if you try it.

Git worktrees whose `.git` file points outside the mounted directory cannot be
used from the container. Setup still reaches `Ready.`, but it reports the hook
step as skipped, and Git reports a missing repository. Mount a plain clone
instead.

## Limitations

**No proof support.** The container profiles declare
`proof_support: unsupported`. Bubblewrap needs namespace privileges that an unprivileged container does not grant.
Thus the proof preflight reports that `bubblewrap` is missing and stops.
It never skips the proof or relaxes its isolation.
CI runs the proof lanes on their configured host.

**No container daemon.** The image supplies development tools, not a Docker or
Podman daemon, and mounts no daemon socket. Release verification uses a container daemon on its configured CI runner.

**Not a production runtime.** The image exists to develop and verify the
repository.

## Update the image

Update the reviewed base index/platform digest in `artifacts.lock.json` and its
Dockerfile projection together. Update packages and account setup directly in
the Dockerfile, and client settings in `devcontainer.json`. No qualification
record hash needs renewal. Run the **Bootstrap qualification** workflow manually
on the candidate branch to qualify the image.
The `development-image` job builds from an empty cache, repeats setup, runs focused environment checks,
and checks the expected proof-capability refusal. Changes to supported entry points or
architectures need their own actual verification evidence.
