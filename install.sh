#!/bin/sh
set -e

# Colors (only when stdout is a terminal and NO_COLOR is unset)
if [ -t 1 ] && [ -z "${NO_COLOR:-}" ]; then
    CYAN='\033[0;36m'
    GREEN='\033[0;32m'
    DIM='\033[2m'
    BOLD='\033[1m'
    NC='\033[0m'
else
    CYAN=''
    GREEN=''
    DIM=''
    BOLD=''
    NC=''
fi

printf '%b\n' "${CYAN}${BOLD}sila (صِلَة)${NC} — switch AI coding agents without losing your place"
printf '%b\n\n' "${DIM}Created by Jad Madi (@jadmadi on X.com)${NC}"

INSTALL_DIR="${SILA_INSTALL_DIR:-${HOME}/.local/bin}"
mkdir -p "${INSTALL_DIR}"
INSTALL_DIR="$(cd "${INSTALL_DIR}" && pwd)"

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH="$(uname -m)"

case "${ARCH}" in
    x86_64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *) printf 'Unsupported architecture: %s\n' "${ARCH}" >&2; exit 1 ;;
esac

case "${OS}" in
    linux|darwin) ;;
    *) printf 'Unsupported OS: %s\n' "${OS}" >&2; exit 1 ;;
esac

TARGET_BIN="${INSTALL_DIR}/sila"

if [ "${SILA_INSTALL_SOURCE:-0}" = "1" ]; then
    command -v go >/dev/null 2>&1 || { printf 'SILA_INSTALL_SOURCE=1 requires go on PATH\n' >&2; exit 1; }
    printf '%b\n' "Installing via ${BOLD}go install${NC} (source build requested via SILA_INSTALL_SOURCE=1)..."
    GOBIN="${INSTALL_DIR}" go install "github.com/jadmadi/sila/cmd/sila@${SILA_VERSION:-latest}"
else
    # Resolve ONE pinned release tag from GitHub Releases, then fetch metadata,
    # checksums, and the binary from that exact tag.
    if [ -n "${SILA_VERSION:-}" ]; then
        RELEASE_TAG="${SILA_VERSION}"
    else
        LATEST_REDIRECT="$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/jadmadi/sila/releases/latest)" || {
            printf 'Could not resolve the latest release. Visit https://github.com/jadmadi/sila/releases\n' >&2
            exit 1
        }
        RELEASE_TAG="${LATEST_REDIRECT##*/}"
    fi
    case "${RELEASE_TAG}" in
        v[0-9]*.[0-9]*.[0-9]*) ;;
        *) printf 'Resolved release tag %s is not a valid SemVer release\n' "${RELEASE_TAG}" >&2; exit 1 ;;
    esac

    RELEASE_BASE="https://github.com/jadmadi/sila/releases/download/${RELEASE_TAG}"
    ASSET="sila-${OS}-${ARCH}"
    RELEASE_URL="${RELEASE_BASE}/${ASSET}"
    METADATA_URL="${RELEASE_BASE}/release-metadata.json"

    printf '%b\n' "Downloading ${BOLD}${RELEASE_TAG}${NC} from ${DIM}${RELEASE_URL}${NC}..."

    if [ "${SILA_NO_VERIFY:-0}" = "1" ]; then
        printf 'Warning: SILA_NO_VERIFY=1 — skipping release metadata and checksum verification.\n' >&2
    else
        METADATA="$(curl -fsSL "${METADATA_URL}")" || { printf 'Failed to download release metadata\n' >&2; exit 1; }
        printf '%s' "${METADATA}" | grep -Eq '"version"[[:space:]]*:[[:space:]]*"v[0-9]+\.[0-9]+\.[0-9]+' || { printf 'Invalid release metadata version\n' >&2; exit 1; }
        printf '%s' "${METADATA}" | grep -Eq '"mcp_contract_sha256"[[:space:]]*:[[:space:]]*"[0-9a-f]{64}"' || { printf 'Invalid release metadata contract\n' >&2; exit 1; }
        printf '%s' "${METADATA}" | grep -Fq "\"${RELEASE_TAG}\"" || { printf 'Release metadata does not match %s\n' "${RELEASE_TAG}" >&2; exit 1; }
    fi

    TMP_BIN="$(mktemp "${INSTALL_DIR}/.sila.XXXXXX")"
    trap 'rm -f "${TMP_BIN}"' EXIT
    curl -fsSL -o "${TMP_BIN}" "${RELEASE_URL}" || {
        printf 'Failed to download release binary. Visit https://github.com/jadmadi/sila/releases\n' >&2
        exit 1
    }

    if [ "${SILA_NO_VERIFY:-0}" != "1" ]; then
        EXPECTED="$(curl -fsSL "${RELEASE_BASE}/checksums.txt" | awk -v asset="${ASSET}" '$2 == asset {print $1}')"
        [ -n "${EXPECTED}" ] || { printf 'Release checksum missing for %s\n' "${ASSET}" >&2; exit 1; }
        if command -v sha256sum >/dev/null 2>&1; then
            ACTUAL="$(sha256sum "${TMP_BIN}" | awk '{print $1}')"
        else
            ACTUAL="$(shasum -a 256 "${TMP_BIN}" | awk '{print $1}')"
        fi
        [ "${ACTUAL}" = "${EXPECTED}" ] || { printf 'Release checksum mismatch for %s\n' "${ASSET}" >&2; exit 1; }
    fi

    chmod +x "${TMP_BIN}"
    mv -f "${TMP_BIN}" "${TARGET_BIN}"
    trap - EXIT
fi

printf '%b\n' "\n${GREEN}✔ Installed successfully:${NC} ${BOLD}${TARGET_BIN}${NC}"

case ":${PATH}:" in
    *":${INSTALL_DIR}:"*) ;;
    *)
        printf '%b\n' "${DIM}Note: Add ${INSTALL_DIR} to your PATH in ~/.bashrc or ~/.zshrc:${NC}"
        printf '  export PATH="%s:$PATH"\n\n' "${INSTALL_DIR}"
        ;;
esac

"${TARGET_BIN}" --version 2>/dev/null || true
printf '%b\n' "\n${BOLD}Quickstart:${NC}"
printf '%b\n' "  1. Inspect local sources:   ${CYAN}sila sources${NC}"
printf '%b\n' "  2. Run offline walkthrough: ${CYAN}sila demo${NC}"
printf '%b\n' "  3. Record a handoff:        ${CYAN}sila handoff \"<summary>\"${NC}\n"
