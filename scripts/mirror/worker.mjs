const ALLOWED_PATH = /^\/(?:MetaCubeX\/meta-rules-dat\/meta\/geo\/(?:geosite|geoip)\/[a-zA-Z0-9_!@.-]+\.(?:mrs|yaml)|leeechsh\/meta-custom-rules-dat\/meta\/geosite\/(?:custom-(?:direct|proxy)\.(?:mrs|yaml)|fake-ip-real\.yaml))$/;
const GEO_PATH = /^\/MetaCubeX\/meta-rules-dat\/release\/(?:geoip\.dat|geosite\.dat|country\.mmdb)$/;
const ASN_PATH = '/xishang0128/geoip/releases/download/latest/GeoLite2-ASN.mmdb';

const LATEST = '/leeechsh/fastpeer/releases/latest/download/update.json';
const RELEASES = '/leeechsh/fastpeer/releases/';
const INSTALLERS = new Set(['install-mirror.sh', 'install-mirror.ps1']);
const TAG_MANIFEST = /^\/leeechsh\/fastpeer\/releases\/download\/fastpeer-v\d+\.\d+\.\d+\/update\.json$/;
const PACKAGE = /^\/leeechsh\/fastpeer\/releases\/download\/fastpeer-v(\d+\.\d+\.\d+)\/fastpeer-\1-(?:(?:windows-x86_64|macos-(?:x86_64|arm64))\.zip|linux-(?:x86_64|aarch64)\.tar\.gz)$/;

async function fetchUpstream(path, fetcher) {
    const asset = path.startsWith(RELEASES + 'latest/download/') ? path.split('/').pop() : '';
    const installer = INSTALLERS.has(asset);
    const release = installer || path === ASN_PATH || path === LATEST || PACKAGE.test(path);
    let target = new URL(`https://${release ? 'github.com' : 'raw.githubusercontent.com'}${path}`);
    const signal = AbortSignal.timeout(PACKAGE.test(path) ? 240000 : 30000);
    for (let hop = 0; hop < 4; hop++) {
        const response = await fetcher(target.toString(), { redirect: 'manual', signal });
        if (![301, 302, 303, 307, 308].includes(response.status) || !release) return response;
        const location = response.headers.get('Location');
        await response.body?.cancel();
        if (!location) throw new Error('Missing release redirect');
        const next = new URL(location, target);
        // Follow only this repository's versioned manifest and GitHub's asset CDN.
        if (next.protocol !== 'https:' || next.port || next.username || next.password ||
            !(next.hostname === 'release-assets.githubusercontent.com' ||
              (next.hostname === 'github.com' && !next.search && ((path === ASN_PATH && next.pathname === ASN_PATH) ||
                (path === LATEST && hop === 0 && TAG_MANIFEST.test(next.pathname)) ||
                (installer && hop === 0 && next.pathname.endsWith('/' + asset) &&
                 TAG_MANIFEST.test(next.pathname.slice(0, -asset.length) + 'update.json')))))) {
            throw new Error('Disallowed release redirect');
        }
        target = next;
    }
    throw new Error('Too many release redirects');
}

export async function handleRequest(request, ctx, dependencies = {}) {
    const url = new URL(request.url);
    const install = url.pathname === '/fastpeer/install' || url.pathname === '/fastpeer/';
    let source = url.pathname;
    if (install) {
        const os = url.searchParams.getAll('os');
        if ([...url.searchParams.keys()].some(key => key !== 'os') ||
            os.length > 1 || (os.length && os[0] !== 'windows')) return new Response('Unknown platform', {status: 400});
        source = RELEASES + 'latest/download/install-mirror.' + (os.length ? 'ps1' : 'sh');
    }
    if (!install && !ALLOWED_PATH.test(url.pathname) && !GEO_PATH.test(url.pathname) && url.pathname !== ASN_PATH &&
        url.pathname !== LATEST && !PACKAGE.test(url.pathname)) {
        return new Response('Not found', { status: 404 });
    }
    if (!['GET', 'HEAD'].includes(request.method)) {
        return new Response('Method not allowed', { status: 405, headers: { Allow: 'GET, HEAD' } });
    }
    const cache = dependencies.cache || caches.default;
    const fetcher = dependencies.fetcher || fetch;
    // Ignore client query strings and headers to keep cache keys stable and credentials private.
    url.search = '';
    url.pathname = source;
    const key = new Request(url.toString());
    let response = await cache.match(key);
    if (!response) {
        let upstream;
        try {
            upstream = await fetchUpstream(url.pathname, fetcher);
        } catch (error) {
            console.error('Rule mirror fetch failed', JSON.stringify({
                path: url.pathname, name: error?.name, message: error?.message
            }));
            return new Response('Upstream unavailable', {
                status: 502, headers: { 'X-Mirror-Error': 'fetch-failed' }
            });
        }
        if (upstream.status !== 200) {
            console.error('Rule mirror upstream rejected', JSON.stringify({
                path: url.pathname, status: upstream.status
            }));
            await upstream.body?.cancel();
            return new Response('Upstream unavailable', {
                status: upstream.status === 404 ? 404 : 502,
                headers: { 'X-Mirror-Error': 'upstream-status', 'X-Upstream-Status': String(upstream.status) }
            });
        }
        response = new Response(upstream.body, {
            headers: {
                'Content-Type': install ? 'text/plain; charset=utf-8' : url.pathname === LATEST ? 'application/json' : url.pathname.endsWith('.yaml') ? 'text/yaml; charset=utf-8' : 'application/octet-stream',
                'Cache-Control': (install || url.pathname === LATEST) ? 'public, max-age=30' : PACKAGE.test(url.pathname) ? 'public, max-age=86400' : 'public, max-age=3600',
                'X-Content-Type-Options': 'nosniff'
            }
        });
        ctx.waitUntil(cache.put(key, response.clone()).catch(() => {}));
    }
    // The outer ESA CDN may ignore query parameters. Cache only the typed key above.
    if (install) {
        const headers = new Headers(response.headers);
        headers.set('Cache-Control', 'private, no-store');
        return new Response(request.method === 'HEAD' ? null : response.body, {headers});
    }
    return request.method === 'HEAD' ? new Response(null, { headers: response.headers }) : response;
}

export default {
    fetch(request, env, ctx) {
        return handleRequest(request, ctx);
    }
};
