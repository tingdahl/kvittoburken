#!/usr/bin/env node
import { pathToFileURL } from 'node:url';

export const ROLLING_TAGS = new Set(['latest', 'edge']);
export const PROD_VERSION_RE = /^v?\d+\.\d+\.\d+(?:\.\d+)?$/;
export const INDEX_MEDIA_TYPES = new Set([
  'application/vnd.oci.image.index.v1+json',
  'application/vnd.docker.distribution.manifest.list.v2+json',
]);

const GITHUB_API_VERSION = '2022-11-28';
const GITHUB_API_BASE = 'https://api.github.com';
const GHCR_BASE = 'https://ghcr.io';
const MANIFEST_ACCEPT_HEADER = [
  'application/vnd.oci.image.index.v1+json',
  'application/vnd.docker.distribution.manifest.list.v2+json',
  'application/vnd.oci.image.manifest.v1+json',
  'application/vnd.docker.distribution.manifest.v2+json',
].join(', ');
const MS_PER_DAY = 86_400_000;

export function isProdVersionTag(tag) {
  return PROD_VERSION_RE.test(tag);
}

/**
 * Classifies container package versions into kept tagged, prod versions to delete,
 * and untagged versions (which still need OCI child-digest inspection before deletion).
 */
export function planTagRetention(
  versions,
  { minProdKeep = 5, maxProdAgeDays = 90, nowMs = Date.now() } = {},
) {
  const cutoffMs = nowMs - maxProdAgeDays * MS_PER_DAY;
  const untagged = [];
  const alwaysKeep = [];
  const alwaysKeepIds = new Set();
  const prodVersions = [];

  for (const version of versions) {
    const tags = version.metadata?.container?.tags ?? [];
    if (tags.length === 0) {
      untagged.push(version);
      continue;
    }

    const hasProdTag = tags.some((tag) => isProdVersionTag(tag));
    const hasRollingTag = tags.some((tag) => ROLLING_TAGS.has(tag));
    const hasCustomTag = tags.some((tag) => !ROLLING_TAGS.has(tag) && !isProdVersionTag(tag));

    if (hasRollingTag || hasCustomTag) {
      alwaysKeep.push(version);
      alwaysKeepIds.add(version.id);
    }
    if (hasProdTag) {
      prodVersions.push(version);
    }
  }

  prodVersions.sort((a, b) => {
    const timeDiff = Date.parse(b.created_at) - Date.parse(a.created_at);
    if (timeDiff !== 0) {
      return timeDiff;
    }
    return Number(b.id) - Number(a.id);
  });

  const keptTagged = [...alwaysKeep];
  const prodToDelete = [];

  for (let index = 0; index < prodVersions.length; index++) {
    const version = prodVersions[index];
    if (alwaysKeepIds.has(version.id)) {
      continue;
    }
    const createdMs = Date.parse(version.created_at);
    if (index < minProdKeep || createdMs >= cutoffMs) {
      keptTagged.push(version);
    } else {
      prodToDelete.push(version);
    }
  }

  return { keptTagged, prodToDelete, untagged };
}

/**
 * Inspects OCI indexes/manifest lists for all kept tagged versions and returns
 * the set of child digests (platform images, attestations, nested indexes) referenced by them.
 * Throws on any registry failure so untagged child manifests are never deleted blindly.
 */
export async function collectReferencedDigests({
  owner,
  pkg,
  keptTagged,
  actor,
  token,
  fetchImpl = fetch,
}) {
  const referencedDigests = new Set();
  if (keptTagged.length === 0) {
    return referencedDigests;
  }

  const repoPath = `${owner.toLowerCase()}/${pkg.toLowerCase()}`;
  const basicAuth = Buffer.from(`${actor}:${token}`).toString('base64');
  const tokenUrl = `${GHCR_BASE}/token?service=ghcr.io&scope=${encodeURIComponent(`repository:${repoPath}:pull`)}`;

  const tokenRes = await fetchImpl(tokenUrl, {
    headers: {
      Authorization: `Basic ${basicAuth}`,
    },
  });
  if (!tokenRes.ok) {
    throw new Error(`Failed to obtain GHCR pull token (${tokenRes.status}): ${await tokenRes.text()}`);
  }
  const tokenData = await tokenRes.json();
  const registryToken = tokenData.token || tokenData.access_token;
  if (!registryToken) {
    throw new Error('GHCR token response did not include a token');
  }

  const visited = new Set();

  async function inspectManifest(digest) {
    if (!digest || visited.has(digest)) {
      return;
    }
    visited.add(digest);

    const manifestUrl = `${GHCR_BASE}/v2/${repoPath}/manifests/${digest}`;
    const res = await fetchImpl(manifestUrl, {
      headers: {
        Authorization: `Bearer ${registryToken}`,
        Accept: MANIFEST_ACCEPT_HEADER,
      },
    });
    if (!res.ok) {
      throw new Error(`Failed to fetch GHCR manifest ${digest} (${res.status}): ${await res.text()}`);
    }

    const manifest = await res.json();
    if (!Array.isArray(manifest.manifests)) {
      return;
    }

    for (const entry of manifest.manifests) {
      if (!entry?.digest) {
        continue;
      }
      referencedDigests.add(entry.digest);
      if (INDEX_MEDIA_TYPES.has(entry.mediaType)) {
        await inspectManifest(entry.digest);
      }
    }
  }

  for (const version of keptTagged) {
    await inspectManifest(version.name);
  }

  return referencedDigests;
}

function normalizeOwnerType(ownerType) {
  if (ownerType === 'org' || ownerType === 'orgs') {
    return 'orgs';
  }
  if (ownerType === 'user' || ownerType === 'users') {
    return 'users';
  }
  throw new Error(`Invalid --owner-type value: ${ownerType} (expected "org", "orgs", "user", or "users")`);
}

async function resolveOwnerSegment({ owner, ownerType, token, fetchImpl }) {
  if (ownerType) {
    return normalizeOwnerType(ownerType);
  }
  const res = await fetchImpl(`${GITHUB_API_BASE}/users/${encodeURIComponent(owner)}`, {
    headers: {
      Authorization: `Bearer ${token}`,
      Accept: 'application/vnd.github+json',
      'X-GitHub-Api-Version': GITHUB_API_VERSION,
    },
  });
  if (!res.ok) {
    throw new Error(`Failed to determine owner type for ${owner} (${res.status}): ${await res.text()}`);
  }
  const data = await res.json();
  return data.type === 'Organization' ? 'orgs' : 'users';
}

export async function prunePackageVersions({
  owner,
  pkg,
  ownerType,
  token,
  actor,
  minProdKeep = 5,
  maxProdAgeDays = 90,
  dryRun = false,
  nowMs = Date.now(),
  fetchImpl = fetch,
  log = console.log,
}) {
  if (!owner || !pkg) {
    throw new Error('owner and pkg are required');
  }
  if (!token) {
    throw new Error('GitHub token is required (set GH_TOKEN or GITHUB_TOKEN)');
  }

  const effectiveActor = actor || owner;
  const ownerSegment = await resolveOwnerSegment({ owner, ownerType, token, fetchImpl });
  const baseUrl = `${GITHUB_API_BASE}/${ownerSegment}/${encodeURIComponent(owner)}/packages/container/${encodeURIComponent(pkg)}/versions`;
  const apiHeaders = {
    Authorization: `Bearer ${token}`,
    Accept: 'application/vnd.github+json',
    'X-GitHub-Api-Version': GITHUB_API_VERSION,
  };

  const versions = [];
  for (let page = 1; ; page++) {
    const res = await fetchImpl(`${baseUrl}?per_page=100&page=${page}`, {
      headers: apiHeaders,
    });
    if (res.status === 404 && page === 1) {
      log(`Package ghcr.io/${owner.toLowerCase()}/${pkg.toLowerCase()} not found (404); nothing to prune.`);
      return { keptTagged: [], prodToDelete: [], keptUntagged: [], untaggedToDelete: [] };
    }
    if (!res.ok) {
      throw new Error(`Failed to list package versions (page ${page}, ${res.status}): ${await res.text()}`);
    }
    const pageItems = await res.json();
    versions.push(...pageItems);
    if (pageItems.length < 100) {
      break;
    }
  }

  const { keptTagged, prodToDelete, untagged } = planTagRetention(versions, {
    minProdKeep,
    maxProdAgeDays,
    nowMs,
  });

  let keptUntagged = [];
  let untaggedToDelete = [];

  if (untagged.length > 0) {
    const referencedDigests = await collectReferencedDigests({
      owner,
      pkg,
      keptTagged,
      actor: effectiveActor,
      token,
      fetchImpl,
    });
    for (const version of untagged) {
      if (referencedDigests.has(version.name)) {
        keptUntagged.push(version);
      } else {
        untaggedToDelete.push(version);
      }
    }
  }

  const deleteVersion = async (version, reason) => {
    const tags = version.metadata?.container?.tags ?? [];
    const label = tags.length > 0 ? tags.join(', ') : 'untagged';
    if (dryRun) {
      log(`[dry-run] Would delete ${reason} version id=${version.id} (${version.name}, tags=[${label}])`);
      return;
    }
    const res = await fetchImpl(`${baseUrl}/${version.id}`, {
      method: 'DELETE',
      headers: apiHeaders,
    });
    if (!res.ok) {
      throw new Error(`Failed to delete ${reason} version id=${version.id} (${res.status}): ${await res.text()}`);
    }
    log(`Deleted ${reason} version id=${version.id} (${version.name}, tags=[${label}])`);
  };

  for (const version of prodToDelete) {
    await deleteVersion(version, 'expired-prod');
  }
  for (const version of untaggedToDelete) {
    await deleteVersion(version, 'unreferenced-untagged');
  }

  log(
    `GHCR prune summary for ${ownerSegment}/${owner}/${pkg}: ` +
      `keptTagged=${keptTagged.length}, ` +
      `${dryRun ? 'wouldDeleteProd' : 'deletedProd'}=${prodToDelete.length}, ` +
      `keptReferencedUntagged=${keptUntagged.length}, ` +
      `${dryRun ? 'wouldDeleteUntagged' : 'deletedUntagged'}=${untaggedToDelete.length}`,
  );

  return { keptTagged, prodToDelete, keptUntagged, untaggedToDelete };
}

function parseNonNegativeInt(raw, flagName, { min = 0 } = {}) {
  if (!/^\d+$/.test(raw)) {
    throw new Error(`Invalid value for ${flagName}: ${raw} (expected integer >= ${min})`);
  }
  const value = Number.parseInt(raw, 10);
  if (value < min) {
    throw new Error(`Invalid value for ${flagName}: ${raw} (expected integer >= ${min})`);
  }
  return value;
}

function parseArgs(argv) {
  const opts = {
    repo: process.env.GITHUB_REPOSITORY ?? '',
    pkg: '',
    ownerType: '',
    minProdKeep: 5,
    maxProdAgeDays: 90,
    dryRun: false,
  };

  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    const readValue = () => {
      if (i + 1 >= argv.length) {
        throw new Error(`Missing value for ${arg}`);
      }
      return argv[++i];
    };

    if (arg === '--dry-run') {
      opts.dryRun = true;
    } else if (arg.startsWith('--repo=')) {
      opts.repo = arg.slice('--repo='.length);
    } else if (arg === '--repo') {
      opts.repo = readValue();
    } else if (arg.startsWith('--package=')) {
      opts.pkg = arg.slice('--package='.length);
    } else if (arg === '--package') {
      opts.pkg = readValue();
    } else if (arg.startsWith('--owner-type=')) {
      opts.ownerType = arg.slice('--owner-type='.length);
    } else if (arg === '--owner-type') {
      opts.ownerType = readValue();
    } else if (arg.startsWith('--min-prod-keep=')) {
      opts.minProdKeep = parseNonNegativeInt(arg.slice('--min-prod-keep='.length), '--min-prod-keep', { min: 1 });
    } else if (arg === '--min-prod-keep') {
      opts.minProdKeep = parseNonNegativeInt(readValue(), '--min-prod-keep', { min: 1 });
    } else if (arg.startsWith('--max-prod-age-days=')) {
      opts.maxProdAgeDays = parseNonNegativeInt(arg.slice('--max-prod-age-days='.length), '--max-prod-age-days', { min: 0 });
    } else if (arg === '--max-prod-age-days') {
      opts.maxProdAgeDays = parseNonNegativeInt(readValue(), '--max-prod-age-days', { min: 0 });
    } else {
      throw new Error(`Unknown argument: ${arg}`);
    }
  }

  return opts;
}

async function main() {
  const opts = parseArgs(process.argv.slice(2));
  const [owner, repoName] = opts.repo.split('/');
  const pkg = opts.pkg || repoName;
  if (!owner || !pkg) {
    throw new Error('Could not determine owner/package. Pass --repo=owner/repo or set GITHUB_REPOSITORY.');
  }

  const token = process.env.GH_TOKEN || process.env.GITHUB_TOKEN;
  const actor = process.env.GITHUB_ACTOR || owner;

  await prunePackageVersions({
    owner,
    pkg,
    ownerType: opts.ownerType || undefined,
    token,
    actor,
    minProdKeep: opts.minProdKeep,
    maxProdAgeDays: opts.maxProdAgeDays,
    dryRun: opts.dryRun,
  });
}

if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  main().catch((err) => {
    console.error(`prune_ghcr: ${err.message}`);
    process.exit(1);
  });
}
