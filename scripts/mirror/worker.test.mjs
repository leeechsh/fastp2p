import test from 'node:test';
import assert from 'node:assert/strict';
import {handleRequest} from './worker.mjs';

const root = '/leeechsh/fastpeer/releases/';
const tag = root + 'download/fastpeer-v0.2.2/';
const latest = root + 'latest/download/update.json';
const asset = 'fastpeer-0.2.2-linux-x86_64.tar.gz';
const cdn = 'https://release-assets.githubusercontent.com/file?signature=test';

async function run(path, steps) {
    const fetched = [];
    const stored = [];
    const pending = [];
    const response = await handleRequest(new Request('https://mirror.example' + path), {
        waitUntil(task) { pending.push(task); }
    }, {
        cache: {match: async () => undefined, put: async key => stored.push(key.url)},
        fetcher: async (url, init) => {
            fetched.push(url);
            assert.equal(init.redirect, 'manual');
            const next = steps.shift();
            if (next === 200) return new Response('ok');
            return new Response(null, {status: 302, headers: {Location: next}});
        }
    });
    await Promise.all(pending);
    return {response, fetched, stored};
}
test('manifest follows repository and CDN redirects; cache ignores user query', async () => {
    const {response, fetched, stored} = await run(latest+'?ignore=test', [tag+'update.json', cdn, 200]);
    assert.equal(response.status, 200);
    assert.equal(response.headers.get('Cache-Control'), 'public, max-age=30');
    assert.deepEqual(fetched, ['https://github.com'+latest, 'https://github.com'+tag+'update.json', cdn]);
    assert.deepEqual(stored, ['https://mirror.example'+latest]);
});
test('versioned package and original rules', async () => {
    const {response} = await run(tag+asset, [cdn, 200]);
    assert.equal(response.status, 200);
    assert.equal(response.headers.get('Cache-Control'), 'public, max-age=86400');
    const rule = '/MetaCubeX/meta-rules-dat/meta/geo/geosite/cn.mrs';
    assert.deepEqual((await run(rule, [200])).fetched, ['https://raw.githubusercontent.com'+rule]);
});
test('reject unrelated assets and redirects', async () => {
    for (const name of [asset.replace('0.2.2','0.2.1'), 'install.sh', 'unknown.exe']) {
        const {response, fetched} = await run(tag+name, []);
        assert.equal(response.status, 404);
        assert.deepEqual(fetched, []);
    }
    for (const next of ['https://example.com/file', tag+asset, '//github.com/other/repo/update.json']) {
        const {response, stored} = await run(latest, [next]);
        assert.equal(response.status, 502);
        assert.deepEqual(stored, []);
    }
});
test('installer aliases use different cache keys and never cache by platform at ESA', async () => {
    for (const entry of ['/fastpeer/install','/fastpeer/']) for (const [query, file] of [['','install-mirror.sh'],['?os=windows','install-mirror.ps1']]) {
        const r = await run(entry+query, [tag+file, cdn, 200]);
        assert.equal(r.response.status, 200);
        assert.equal(r.response.headers.get('Cache-Control'), 'private, no-store');
        assert.deepEqual(r.stored, ['https://mirror.example'+root+'latest/download/'+file]);
        assert.equal(r.fetched[0], 'https://github.com'+root+'latest/download/'+file);
    }
    assert.equal((await run('/fastpeer/install?os=win', [])).response.status, 400);
    assert.equal((await run('/fastpeer/install', [tag+'install-mirror.ps1'])).response.status, 502);
});
