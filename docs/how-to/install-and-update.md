# How to install and update galaxio

Choose an installation method for your environment, add the binary to your `PATH` if needed, and keep your installation up to date.

For full flag and environment variable details, see the [CLI Reference](../reference/cli.md).

## Install on macOS or Linux

If you want a prebuilt binary without installing Go, run the shell installer:

```sh
curl -fsSL https://raw.githubusercontent.com/galax-io/galaxio-cli/main/scripts/install.sh | sh
```

If you need a specific release or a different target directory (the default is `$HOME/.local/bin`), pass `GALAXIO_VERSION` or `GALAXIO_BIN_DIR`:

```sh
curl -fsSL https://raw.githubusercontent.com/galax-io/galaxio-cli/main/scripts/install.sh | \
  GALAXIO_VERSION=0.15.0 GALAXIO_BIN_DIR=/usr/local/bin sh
```

If you are behind a corporate proxy, set `https_proxy` before invoking `sh`.

If Go 1.27.1 or later is already installed, you can install from source instead:

```sh
go install github.com/galax-io/galaxio-cli/cmd/galaxio@latest
```

## Install on Windows

Windows does not provide a POSIX shell for `scripts/install.sh`. Choose one of these options:

- **With Go 1.27.1+**:

  ```powershell
  go install github.com/galax-io/galaxio-cli/cmd/galaxio@latest
  ```

- **Without Go**: download `galaxio_<version>_windows_<arch>.zip` and `checksums.txt` from [GitHub Releases](https://github.com/galax-io/galaxio-cli/releases), verify the SHA-256 checksum, extract `galaxio.exe`, and place it in a directory on your `Path` (for example `C:\Users\<you>\bin`).

## Install manually from a release archive

If GitHub API rate limits block the shell installer or you need offline verification:

1. Download `galaxio_<version>_<os>_<arch>.tar.gz` (or `.zip` on Windows) and `checksums.txt` from [GitHub Releases](https://github.com/galax-io/galaxio-cli/releases).
2. Verify the archive checksum against `checksums.txt`.
3. Extract `galaxio` (or `galaxio.exe`) and move it to a directory on your `PATH`.

## Run via Docker without local installation

To run `galaxio` inside a container against your current working directory, mount `$PWD` and set it as the working directory:

```sh
docker run --rm -v "$PWD":/work -w /work galaxioteam/galaxio:latest template list
```

If you need a reproducible build in CI, pin a version tag (`galaxioteam/galaxio:<release-version>`) or minor alias (`galaxioteam/galaxio:<major.minor>`).

## Configure `PATH` and shell completions

Verify the binary is reachable:

```sh
galaxio --version
```

If `galaxio` is not found, add the install directory to your shell configuration and open a new terminal:

- **macOS / Linux (`scripts/install.sh` default)**:
  ```sh
  export PATH="$HOME/.local/bin:$PATH"
  ```
- **macOS / Linux (`go install` default)**:
  ```sh
  export PATH="$(go env GOPATH)/bin:$PATH"
  ```
- **Windows (`go install` or custom `bin` directory)**:
  ```cmd
  setx Path "%Path%;%USERPROFILE%\go\bin"
  ```

To enable shell autocompletion (for example in Zsh):

```sh
mkdir -p ~/.zsh/completion
galaxio completion zsh > ~/.zsh/completion/_galaxio
```

Substitute `bash`, `fish`, or `powershell` if you use another shell.

## Resolve common installation failures

- **Unsupported architecture in `scripts/install.sh`**: `scripts/install.sh` accepts `amd64`/`x86_64` and `arm64`/`aarch64`. On other architectures, install with `go install`.
- **Checksum verification fails**: `scripts/install.sh` verifies checksums in a temporary directory and removes it on exit without modifying `$HOME/.local/bin`; re-run the installer or download manually.
- **GitHub API 403 rate limit**: wait for the unauthenticated rate-limit window to reset or download the release archive manually.

## Update an existing binary

Check whether a newer GitHub Release exists before replacing your binary:

```sh
galaxio update --dry-run
```

Apply the latest release (or pin `--version <version>`):

```sh
galaxio update
```

If you installed `galaxio` via `go install` or a package directory without write permissions for your user, either run with appropriate permissions or repeat `go install`.
