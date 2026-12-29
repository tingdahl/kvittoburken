import { describe, it } from 'node:test';
import assert from 'node:assert/strict';
import { planTagRetention, prunePackageVersions } from './prune_ghcr.mjs';

const NOW = Date.parse('2026-12-29T12:00:00Z');
const daysAgo = (days) => new Date(NOW - days * 86_400_000).toISOString();

function makeVersion(id, digest, tags, createdAt) {
  return {
    id,
    name: digest,
    created_at: createdAt,
    metadata: {
      container: {
        tags,
      },
    },
  };
}

function jsonResponse(body, status = 200) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json' },
  });
}

describe('planTagRetention', () => {
  it('keeps all prod images when fewer than 5 exist, even if all are older than 90 days', () => {
    const versions = [
      makeVersion(1, 'sha256:p1', ['26.0101.1.0'], daysAgo(200)),
      makeVersion(2, 'sha256:p2', ['26.0201.2.0'], daysAgo(180)),
      makeVersion(3, 'sha256:p3', ['26.0301.3.0'], daysAgo(150)),
      makeVersion(4, 'sha256:p4', ['26.0401.4.0'], daysAgo(120)),
    ];

    const plan = planTagRetention(versions, { minProdKeep: 5, maxProdAgeDays: 90, nowMs: NOW });
    assert.equal(plan.keptTagged.length, 4);
    assert.equal(plan.prodToDelete.length, 0);
    assert.equal(plan.untagged.length, 0);
  });

  it('keeps all 8 prod images when all are within 90 days', () => {
    const versions = Array.from({ length: 8 }, (_, i) =>
      makeVersion(i + 1, `sha256:p${i + 1}`, [`26.120${i + 1}.1.0`], daysAgo(i * 10)),
    );

    const plan = planTagRetention(versions, { minProdKeep: 5, maxProdAgeDays: 90, nowMs: NOW });
    assert.equal(plan.keptTagged.length, 8);
    assert.equal(plan.prodToDelete.length, 0);
  });

  it('keeps 2 recent + 3 next newest (= 5 total) and deletes the oldest 3 for mixed ages', () => {
    const versions = [
      makeVersion(1, 'sha256:p1', ['26.1220.1.0'], daysAgo(10)),
      makeVersion(2, 'sha256:p2', ['26.1120.2.0'], daysAgo(40)),
      makeVersion(3, 'sha256:p3', ['26.0901.3.0'], daysAgo(100)),
      makeVersion(4, 'sha256:p4', ['26.0801.4.0'], daysAgo(130)),
      makeVersion(5, 'sha256:p5', ['26.0701.5.0'], daysAgo(160)),
      makeVersion(6, 'sha256:p6', ['26.0601.6.0'], daysAgo(190)),
      makeVersion(7, 'sha256:p7', ['26.0501.7.0'], daysAgo(220)),
      makeVersion(8, 'sha256:p8', ['26.0401.8.0'], daysAgo(250)),
    ];

    const plan = planTagRetention(versions, { minProdKeep: 5, maxProdAgeDays: 90, nowMs: NOW });
    assert.deepEqual(
      plan.keptTagged.map((v) => v.id).sort((a, b) => a - b),
      [1, 2, 3, 4, 5],
    );
    assert.deepEqual(
      plan.prodToDelete.map((v) => v.id).sort((a, b) => a - b),
      [6, 7, 8],
    );
  });

  it('counts a prod image also tagged latest as #1 toward the 5-image minimum and always keeps it', () => {
    const versions = [
      makeVersion(10, 'sha256:p10', ['26.0601.10.0', 'latest'], daysAgo(120)),
      makeVersion(9, 'sha256:p9', ['26.0501.9.0'], daysAgo(150)),
      makeVersion(8, 'sha256:p8', ['26.0401.8.0'], daysAgo(180)),
      makeVersion(7, 'sha256:p7', ['26.0301.7.0'], daysAgo(210)),
      makeVersion(6, 'sha256:p6', ['26.0201.6.0'], daysAgo(240)),
      makeVersion(5, 'sha256:p5', ['26.0101.5.0'], daysAgo(270)),
    ];

    const plan = planTagRetention(versions, { minProdKeep: 5, maxProdAgeDays: 90, nowMs: NOW });
    assert.deepEqual(
      plan.keptTagged.map((v) => v.id).sort((a, b) => a - b),
      [6, 7, 8, 9, 10],
    );
    assert.deepEqual(
      plan.prodToDelete.map((v) => v.id),
      [5],
    );
  });

  it('always keeps rolling edge, latest, and unrecognized custom tags', () => {
    const versions = [
      makeVersion(1, 'sha256:edge', ['edge'], daysAgo(300)),
      makeVersion(2, 'sha256:latest', ['latest'], daysAgo(300)),
      makeVersion(3, 'sha256:custom', ['debug-foo'], daysAgo(300)),
      makeVersion(4, 'sha256:untagged', [], daysAgo(1)),
    ];

    const plan = planTagRetention(versions, { minProdKeep: 5, maxProdAgeDays: 90, nowMs: NOW });
    assert.deepEqual(
      plan.keptTagged.map((v) => v.id).sort((a, b) => a - b),
      [1, 2, 3],
    );
    assert.equal(plan.prodToDelete.length, 0);
    assert.deepEqual(
      plan.untagged.map((v) => v.id),
      [4],
    );
  });
});

describe('prunePackageVersions', () => {
  it('protects live multi-arch and attestation children and deletes expired prod + superseded untagged manifests in order', async () => {
    const versions = [
      makeVersion(101, 'sha256:edge-cur', ['edge'], daysAgo(0)),
      makeVersion(102, 'sha256:edge-cur-amd64', [], daysAgo(0)),
      makeVersion(103, 'sha256:edge-cur-arm64', [], daysAgo(0)),
      makeVersion(104, 'sha256:edge-cur-att', [], daysAgo(0)),

      makeVersion(201, 'sha256:edge-old', [], daysAgo(2)),
      makeVersion(202, 'sha256:edge-old-amd64', [], daysAgo(2)),

      makeVersion(301, 'sha256:p1', ['26.1220.1.0', 'latest'], daysAgo(5)),
      makeVersion(302, 'sha256:p1-amd64', [], daysAgo(5)),
      makeVersion(303, 'sha256:p2', ['26.1101.2.0'], daysAgo(100)),
      makeVersion(304, 'sha256:p3', ['26.1001.3.0'], daysAgo(120)),
      makeVersion(305, 'sha256:p4', ['26.0901.4.0'], daysAgo(140)),
      makeVersion(306, 'sha256:p5', ['26.0801.5.0'], daysAgo(160)),

      makeVersion(401, 'sha256:p6-expired', ['26.0701.6.0'], daysAgo(190)),
      makeVersion(402, 'sha256:p6-amd64', [], daysAgo(190)),
      makeVersion(403, 'sha256:p6-arm64', [], daysAgo(190)),
    ];

    const manifests = {
      'sha256:edge-cur': {
        manifests: [
          { digest: 'sha256:edge-cur-amd64', mediaType: 'application/vnd.oci.image.manifest.v1+json' },
          { digest: 'sha256:edge-cur-arm64', mediaType: 'application/vnd.oci.image.manifest.v1+json' },
          { digest: 'sha256:edge-cur-att', mediaType: 'application/vnd.oci.image.manifest.v1+json' },
        ],
      },
      'sha256:p1': {
        manifests: [
          { digest: 'sha256:p1-amd64', mediaType: 'application/vnd.oci.image.manifest.v1+json' },
        ],
      },
      'sha256:p2': { manifests: [] },
      'sha256:p3': { manifests: [] },
      'sha256:p4': { manifests: [] },
      'sha256:p5': { manifests: [] },
    };

    const deleteOrder = [];
    const fetchMock = async (url, init = {}) => {
      if (url === 'https://api.github.com/users/tingdahl') {
        return jsonResponse({ type: 'User' });
      }
      if (url === 'https://api.github.com/users/tingdahl/packages/container/kvittoburken/versions?per_page=100&page=1') {
        return jsonResponse(versions);
      }
      if (url.startsWith('https://ghcr.io/token?')) {
        return jsonResponse({ token: 'reg-tok' });
      }
      if (url.startsWith('https://ghcr.io/v2/tingdahl/kvittoburken/manifests/')) {
        const digest = url.split('/').pop();
        return jsonResponse(manifests[digest] ?? { manifests: [] });
      }
      if (init.method === 'DELETE') {
        const id = Number(url.split('/').pop());
        deleteOrder.push(id);
        return new Response(null, { status: 204 });
      }
      throw new Error(`Unexpected fetch URL: ${url}`);
    };

    const result = await prunePackageVersions({
      owner: 'tingdahl',
      pkg: 'kvittoburken',
      token: 'gh-tok',
      actor: 'github-actions',
      minProdKeep: 5,
      maxProdAgeDays: 90,
      nowMs: NOW,
      fetchImpl: fetchMock,
      log: () => {},
    });

    assert.deepEqual(
      result.keptUntagged.map((v) => v.id).sort((a, b) => a - b),
      [102, 103, 104, 302],
    );
    // Expired prod tagged index (401) must be deleted before unreferenced untagged manifests (201, 202, 402, 403).
    assert.equal(deleteOrder[0], 401);
    assert.deepEqual(
      deleteOrder.slice(1).sort((a, b) => a - b),
      [201, 202, 402, 403],
    );
  });

  it('aborts without deleting any untagged versions when GHCR manifest inspection fails', async () => {
    const versions = [
      makeVersion(1, 'sha256:edge-cur', ['edge'], daysAgo(0)),
      makeVersion(2, 'sha256:edge-cur-amd64', [], daysAgo(0)),
    ];

    const deleteCalls = [];
    const fetchMock = async (url, init = {}) => {
      if (url === 'https://api.github.com/users/my-org') {
        return jsonResponse({ type: 'Organization' });
      }
      if (url === 'https://api.github.com/orgs/my-org/packages/container/kvittoburken/versions?per_page=100&page=1') {
        return jsonResponse(versions);
      }
      if (url.startsWith('https://ghcr.io/token?')) {
        return jsonResponse({ token: 'reg-tok' });
      }
      if (url.startsWith('https://ghcr.io/v2/my-org/kvittoburken/manifests/')) {
        return new Response('registry error', { status: 500 });
      }
      if (init.method === 'DELETE') {
        deleteCalls.push(url);
        return new Response(null, { status: 204 });
      }
      throw new Error(`Unexpected fetch URL: ${url}`);
    };

    await assert.rejects(
      () =>
        prunePackageVersions({
          owner: 'my-org',
          pkg: 'kvittoburken',
          token: 'gh-tok',
          actor: 'github-actions',
          nowMs: NOW,
          fetchImpl: fetchMock,
          log: () => {},
        }),
      /Failed to fetch GHCR manifest/,
    );
    assert.equal(deleteCalls.length, 0);
  });

  it('routes Organization packages to /orgs/ and User packages to /users/', async () => {
    const seenUrls = [];
    const makeFetch = (type) => async (url) => {
      seenUrls.push(url);
      if (url.startsWith('https://api.github.com/users/') && !url.includes('/packages/')) {
        return jsonResponse({ type });
      }
      return jsonResponse([]);
    };

    await prunePackageVersions({
      owner: 'acme-org',
      pkg: 'app',
      token: 'tok',
      fetchImpl: makeFetch('Organization'),
      log: () => {},
    });
    assert.ok(seenUrls.some((u) => u.includes('/orgs/acme-org/packages/container/app/versions')));

    seenUrls.length = 0;
    await prunePackageVersions({
      owner: 'alice',
      pkg: 'app',
      token: 'tok',
      fetchImpl: makeFetch('User'),
      log: () => {},
    });
    assert.ok(seenUrls.some((u) => u.includes('/users/alice/packages/container/app/versions')));
  });

  it('exits cleanly when package does not exist yet (404)', async () => {
    const fetchMock = async (url) => {
      if (url === 'https://api.github.com/users/tingdahl') {
        return jsonResponse({ type: 'User' });
      }
      return new Response('not found', { status: 404 });
    };

    const result = await prunePackageVersions({
      owner: 'tingdahl',
      pkg: 'kvittoburken',
      token: 'tok',
      fetchImpl: fetchMock,
      log: () => {},
    });
    assert.deepEqual(result, {
      keptTagged: [],
      prodToDelete: [],
      keptUntagged: [],
      untaggedToDelete: [],
    });
  });
});
