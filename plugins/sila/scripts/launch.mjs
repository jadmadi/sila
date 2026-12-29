#!/usr/bin/env node
// Sila zero-install cross-platform MCP launcher for Antigravity plugins.
// Resolves local/PATH sila first; otherwise downloads the version-matched
// GitHub Release binary into writable PLUGIN_DATA/bin with SHA-256 verification.
// Security and redirect-hardening patterns adapted from danicat/mcp-app-kit (Apache-2.0).

import { spawn } from 'node:child_process';
import crypto from 'node:crypto';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const DEFAULT_TIMEOUT_MS = 30_000;
const DEFAULT_MAX_REDIRECTS = 5;
const REDIRECT_STATUSES = new Set([301, 302, 303, 307, 308]);
const LOOPBACK_HOSTS = new Set(['127.0.0.1', 'localhost', '[::1]', '::1']);
const SAFE_VERSION_RE = /^[0-9A-Za-z._-]+$/;
const UNEXPANDED_VAR_RE = /^\$\{[A-Za-z0-9_]+\}$/;
const RENAME_RACE_CODES = new Set(['EEXIST', 'EACCES', 'EPERM', 'EBUSY']);

function logErr(msg) {
  process.stderr.write(`[sila-launcher] ${msg}\n`);
}

function safeRealpath(p) {
  try {
    return fs.realpathSync(p);
  } catch {
    return path.resolve(p);
  }
}

function safeUnlink(p) {
  try {
    fs.unlinkSync(p);
  } catch {
    // Ignore cleanup errors.
  }
}

export function isUnexpandedPlaceholder(value) {
  if (typeof value !== 'string') return true;
  const trimmed = value.trim();
  if (!trimmed) return true;
  if (UNEXPANDED_VAR_RE.test(trimmed)) return true;
  return trimmed.includes('${PLUGIN_ROOT}') || trimmed.includes('${PLUGIN_DATA}');
}

export function sanitizeEnvPath(value) {
  return isUnexpandedPlaceholder(value) ? '' : value.trim();
}

export function resolvePluginRoot(env = process.env, scriptUrl = import.meta.url) {
  const envRoot = sanitizeEnvPath(env.PLUGIN_ROOT);
  if (envRoot) return safeRealpath(path.resolve(envRoot));
  const scriptPath = safeRealpath(fileURLToPath(scriptUrl));
  return safeRealpath(path.resolve(path.dirname(scriptPath), '..'));
}

export function resolvePlatformArch(platform = process.platform, arch = process.arch) {
  const osMap = { darwin: 'darwin', linux: 'linux', win32: 'windows' };
  const archMap = { arm64: 'arm64', x64: 'amd64' };
  const osName = osMap[platform];
  const archName = archMap[arch];
  if (!osName || !archName) {
    throw new Error(`Unsupported platform/architecture: ${platform}/${arch}`);
  }
  return { osName, archName, ext: osName === 'windows' ? '.exe' : '' };
}

export function isExecutableFile(filePath, platform = process.platform) {
  try {
    const stat = fs.statSync(filePath);
    if (!stat.isFile()) return false;
    const mode = platform === 'win32' ? fs.constants.R_OK : fs.constants.X_OK;
    fs.accessSync(filePath, mode);
    return true;
  } catch {
    return false;
  }
}

export function findSilaOnPath(env = process.env, platform = process.platform) {
  if (env.SILA_LAUNCHER_IGNORE_PATH === '1') return '';
  const ext = platform === 'win32' ? '.exe' : '';
  const binName = `sila${ext}`;
  const pathVal = env.PATH || env.Path || '';
  const dirs = pathVal.split(path.delimiter).filter(Boolean);
  const home = sanitizeEnvPath(platform === 'win32' ? env.USERPROFILE : env.HOME) || os.homedir();
  if (home && platform !== 'win32') {
    dirs.push(path.join(home, '.local', 'bin'), path.join(home, 'go', 'bin'), '/usr/local/bin');
  }
  for (const dir of dirs) {
    const candidate = path.join(dir, binName);
    if (isExecutableFile(candidate, platform)) return candidate;
  }
  return '';
}

export function resolveCacheDir({ pluginName, env = process.env, platform = process.platform }) {
  const validPluginData = sanitizeEnvPath(env.PLUGIN_DATA);
  if (validPluginData) {
    const resolvedDataDir = path.resolve(validPluginData);
    return { cacheDir: path.join(resolvedDataDir, 'bin'), dataDir: resolvedDataDir };
  }
  const home = sanitizeEnvPath(platform === 'win32' ? env.USERPROFILE : env.HOME) || os.homedir();
  if (!home) throw new Error('Cannot resolve writable cache dir: PLUGIN_DATA and HOME are unset.');
  if (platform === 'darwin') {
    return { cacheDir: path.join(home, 'Library', 'Caches', pluginName, 'bin'), dataDir: '' };
  }
  if (platform === 'win32') {
    const appData = sanitizeEnvPath(env.LOCALAPPDATA) || path.join(home, 'AppData', 'Local');
    return { cacheDir: path.join(appData, pluginName, 'Cache', 'bin'), dataDir: '' };
  }
  const xdg = sanitizeEnvPath(env.XDG_CACHE_HOME) || path.join(home, '.cache');
  return { cacheDir: path.join(xdg, pluginName, 'bin'), dataDir: '' };
}

export function parseChecksums(text) {
  const map = new Map();
  for (const rawLine of text.split(/\r?\n/)) {
    const line = rawLine.trim();
    if (!line || line.startsWith('#')) continue;
    const match = line.match(/^([a-fA-F0-9]{64})\s+\*?(.+)$/);
    if (!match) continue;
    map.set(path.basename(match[2].trim().replace(/^\.\//, '')), match[1].toLowerCase());
  }
  return map;
}

export function sha256File(filePath) {
  const hash = crypto.createHash('sha256');
  const fd = fs.openSync(filePath, 'r');
  try {
    const buf = Buffer.allocUnsafe(64 * 1024);
    let n;
    while ((n = fs.readSync(fd, buf, 0, buf.length, null)) > 0) {
      hash.update(buf.subarray(0, n));
    }
    return hash.digest('hex');
  } finally {
    fs.closeSync(fd);
  }
}

export function validateReleaseUrl(rawUrl, label = 'release URL') {
  let parsed;
  try {
    parsed = new URL(String(rawUrl || '').trim());
  } catch {
    throw new Error(`Invalid ${label}: ${rawUrl}`);
  }
  if (parsed.username || parsed.password) {
    throw new Error(`Refused ${label} with embedded credentials.`);
  }
  if (parsed.protocol !== 'https:' && parsed.protocol !== 'http:') {
    throw new Error(`Unsupported protocol ${parsed.protocol} in ${label}.`);
  }
  if (parsed.protocol === 'http:' && !LOOPBACK_HOSTS.has(parsed.hostname.toLowerCase())) {
    throw new Error(`Insecure ${label}: HTTPS required for non-loopback hosts.`);
  }
  return parsed;
}

export async function fetchOrThrow(url, { timeoutMs = DEFAULT_TIMEOUT_MS, fetchImpl = fetch } = {}) {
  let currentUrl = validateReleaseUrl(url);
  const deadline = Date.now() + timeoutMs;
  for (let hop = 0; ; hop += 1) {
    const remaining = deadline - Date.now();
    if (remaining <= 0) throw new Error(`Timed out fetching ${currentUrl}`);
    const res = await fetchImpl(currentUrl.toString(), {
      redirect: 'manual',
      signal: AbortSignal.timeout(remaining),
      headers: { 'User-Agent': 'sila-antigravity-launcher/1.0' },
    });
    if (REDIRECT_STATUSES.has(res.status)) {
      res.body?.cancel?.().catch(() => {});
      const loc = res.headers?.get?.('location');
      if (!loc) throw new Error(`Redirect without Location from ${currentUrl}`);
      const nextUrl = validateReleaseUrl(new URL(loc.trim(), currentUrl).toString(), 'redirect URL');
      if (currentUrl.protocol === 'https:' && nextUrl.protocol !== 'https:') {
        throw new Error(`Refused HTTPS downgrade redirect to ${nextUrl}`);
      }
      if (hop >= DEFAULT_MAX_REDIRECTS) throw new Error(`Exceeded redirect limit for ${url}`);
      currentUrl = nextUrl;
      continue;
    }
    if (!res.ok) {
      res.body?.cancel?.().catch(() => {});
      throw new Error(`HTTP ${res.status} fetching ${currentUrl}`);
    }
    return res;
  }
}

export function readPluginManifest(pluginRoot) {
  const manifestPath = path.join(pluginRoot, 'plugin.json');
  const parsed = JSON.parse(fs.readFileSync(manifestPath, 'utf8'));
  const name = String(parsed.name || 'sila').trim();
  const version = String(parsed.version || '').trim().replace(/^v/, '');
  if (!version || !SAFE_VERSION_RE.test(version) || version.includes('..')) {
    throw new Error(`Invalid version in ${manifestPath}: ${version}`);
  }
  const repoRaw = typeof parsed.repository === 'string' ? parsed.repository : parsed.repository?.url || '';
  const match = repoRaw.replace(/\.git$/i, '').match(/github\.com\/([^/\s]+)\/([^/\s]+)/i);
  if (!match) throw new Error(`Invalid GitHub repository URL in ${manifestPath}: ${repoRaw}`);
  return { name, version, owner: match[1], repo: match[2] };
}

export function pruneOldVersions(cacheDir, keepFilename) {
  let entries;
  try {
    entries = fs.readdirSync(cacheDir);
  } catch {
    return;
  }
  for (const entry of entries) {
    if (entry === keepFilename || entry.startsWith('.') || !entry.startsWith('sila-v')) continue;
    safeUnlink(path.join(cacheDir, entry));
  }
}

export async function resolveBinary({ pluginRoot, manifest, env = process.env, platform = process.platform, arch = process.arch, fetchImpl = fetch }) {
  const target = resolvePlatformArch(platform, arch);

  // 1. Local dev override inside plugin root (read-only).
  const localDev = path.join(pluginRoot, 'bin', `sila${target.ext}`);
  if (isExecutableFile(localDev, platform)) return localDev;

  // 2. Existing sila binary installed on PATH / ~/.local/bin.
  const onPath = findSilaOnPath(env, platform);
  if (onPath) return onPath;

  // 3. Version-matched cached binary inside writable PLUGIN_DATA/bin.
  const cleanVersion = String(manifest.version || '').trim().replace(/^v/, '');
  if (!cleanVersion || !SAFE_VERSION_RE.test(cleanVersion) || cleanVersion.includes('..')) {
    throw new Error(`Invalid plugin version: ${manifest.version}`);
  }
  const { cacheDir } = resolveCacheDir({ pluginName: manifest.name, env, platform });
  fs.mkdirSync(cacheDir, { recursive: true });
  const cachedFilename = `sila-v${cleanVersion}-${target.osName}-${target.archName}${target.ext}`;
  const cachedPath = path.resolve(cacheDir, cachedFilename);
  if (path.dirname(cachedPath) !== path.resolve(cacheDir)) {
    throw new Error(`Refused cached binary path outside cache directory: ${cachedPath}`);
  }
  if (isExecutableFile(cachedPath, platform)) {
    pruneOldVersions(cacheDir, cachedFilename);
    return cachedPath;
  }

  // 4. Download release asset + verify SHA-256 against checksums.txt.
  const overrideBase = sanitizeEnvPath(env.SILA_RELEASE_BASE_URL);
  const baseUrl = overrideBase
    ? validateReleaseUrl(overrideBase).toString().replace(/\/+$/, '')
    : `https://github.com/${manifest.owner}/${manifest.repo}/releases/download/v${manifest.version}`;
  const checksumsRes = await fetchOrThrow(`${baseUrl}/checksums.txt`, { fetchImpl });
  const checksums = parseChecksums(await checksumsRes.text());

  const candidateAssets = [
    `sila-${target.osName}-${target.archName}${target.ext}`,
    cachedFilename,
  ];
  const assetName = candidateAssets.find((a) => checksums.has(a));
  if (!assetName) {
    throw new Error(`No matching release asset (${candidateAssets.join(' or ')}) in ${baseUrl}/checksums.txt`);
  }
  const expectedSha = checksums.get(assetName);
  const tmpPath = path.join(cacheDir, `.${cachedFilename}.tmp.${process.pid}.${crypto.randomBytes(6).toString('hex')}`);
  let fd = null;
  try {
    logErr(`Downloading ${assetName} (v${manifest.version}) into ${cacheDir}`);
    const res = await fetchOrThrow(`${baseUrl}/${assetName}`, { fetchImpl });
    if (!res.body) {
      throw new Error(`Empty response body downloading ${assetName}`);
    }
    const hash = crypto.createHash('sha256');
    fd = fs.openSync(tmpPath, 'wx', 0o600);
    for await (const chunk of res.body) {
      const buf = Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk);
      hash.update(buf);
      let off = 0;
      while (off < buf.length) off += fs.writeSync(fd, buf, off, buf.length - off);
    }
    fs.fsyncSync(fd);
    fs.closeSync(fd);
    fd = null;
    const actualSha = hash.digest('hex');
    if (actualSha !== expectedSha) {
      throw new Error(`SHA-256 mismatch for ${assetName}: expected ${expectedSha}, got ${actualSha}`);
    }
    if (platform !== 'win32') fs.chmodSync(tmpPath, 0o755);
    try {
      fs.renameSync(tmpPath, cachedPath);
    } catch (renameErr) {
      if (renameErr && RENAME_RACE_CODES.has(renameErr.code) && fs.existsSync(cachedPath) && sha256File(cachedPath) === expectedSha) {
        safeUnlink(tmpPath);
      } else {
        throw renameErr;
      }
    }
  } catch (err) {
    if (fd !== null) {
      try { fs.closeSync(fd); } catch {}
    }
    safeUnlink(tmpPath);
    throw err;
  }

  pruneOldVersions(cacheDir, cachedFilename);
  return cachedPath;
}

export async function main(argv = process.argv.slice(2), env = process.env) {
  const pluginRoot = resolvePluginRoot(env, import.meta.url);
  const manifest = readPluginManifest(pluginRoot);
  const binaryPath = await resolveBinary({ pluginRoot, manifest, env });

  const childEnv = { ...env };
  if (isUnexpandedPlaceholder(childEnv.PLUGIN_DATA)) delete childEnv.PLUGIN_DATA;
  if (isUnexpandedPlaceholder(childEnv.SILA_PLUGIN_DATA)) delete childEnv.SILA_PLUGIN_DATA;
  if (isUnexpandedPlaceholder(childEnv.PLUGIN_ROOT)) childEnv.PLUGIN_ROOT = pluginRoot;

  const args = argv.length > 0 ? argv : ['mcp', '--ui'];
  const child = spawn(binaryPath, args, { stdio: ['inherit', 'inherit', 'inherit'], env: childEnv });

  for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) {
    process.on(sig, () => {
      if (!child.killed) {
        try { child.kill(sig); } catch {}
      }
    });
  }

  await new Promise((resolve, reject) => {
    child.on('error', (err) => reject(new Error(`Failed to spawn ${binaryPath}: ${err.message}`)));
    child.on('exit', (code, signal) => {
      if (signal) {
        process.kill(process.pid, signal);
        resolve();
        return;
      }
      process.exitCode = code ?? 1;
      resolve();
    });
  });
}

if (process.argv[1] && safeRealpath(fileURLToPath(import.meta.url)) === safeRealpath(process.argv[1])) {
  main().catch((err) => {
    logErr(err?.message || String(err));
    process.exit(1);
  });
}
