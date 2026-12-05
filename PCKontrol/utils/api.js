import AsyncStorage from '@react-native-async-storage/async-storage';
import {
    hmacSha256Hex,
    encryptStringToBase64,
    decryptBase64ToString,
} from './crypto';

function generateNonce() {
    return `${Math.random().toString(36).slice(2, 10)}${Math.random().toString(36).slice(2, 10)}`;
}

export async function getStoredConnection() {
    const [rawIp, rawPort, rawToken] = await Promise.all([
        AsyncStorage.getItem('@pc_ip_address'),
        AsyncStorage.getItem('@pc_port'),
        AsyncStorage.getItem('@pc_token'),
    ]);

    const ip = rawIp?.trim() || '';
    const port = rawPort?.trim() || '9090';
    const token = rawToken?.trim() || '';
    const baseUrl = ip ? `http://${ip}:${port}` : '';

    return { ip, port, token, baseUrl };
}

export function getAuthHeaders(token, extraHeaders = {}) {
    if (!token) return { ...extraHeaders };
    const ts = String(Date.now());
    const nonce = generateNonce();
    const sig = hmacSha256Hex(token, `${ts}:${nonce}`);
    return {
        ...extraHeaders,
        'X-Auth-Timestamp': ts,
        'X-Auth-Nonce': nonce,
        'X-Auth-Signature': sig,
    };
}

export function getWsAuthQuery(token) {
    if (!token) return '';
    const ts = String(Date.now());
    const nonce = generateNonce();
    const sig = hmacSha256Hex(token, `${ts}:${nonce}`);
    return `?ts=${encodeURIComponent(ts)}&nonce=${encodeURIComponent(nonce)}&sig=${encodeURIComponent(sig)}`;
}

export function encryptUrlQuery(url, token) {
    if (!token) return url;
    const qIdx = url.indexOf('?');
    if (qIdx === -1) return url;

    const base = url.slice(0, qIdx);
    const rawQuery = url.slice(qIdx + 1);
    if (!rawQuery) return base;

    const params = {};
    for (const pair of rawQuery.split('&')) {
        if (!pair) continue;
        const eqIdx = pair.indexOf('=');
        const k = eqIdx === -1 ? decodeURIComponent(pair) : decodeURIComponent(pair.slice(0, eqIdx));
        const v = eqIdx === -1 ? '' : decodeURIComponent(pair.slice(eqIdx + 1));
        params[k] = v;
    }
    const enc = encryptStringToBase64(token, JSON.stringify(params));
    return `${base}?enc=${encodeURIComponent(enc)}`;
}

export async function authFetch(url, options = {}, tokenOverride = null) {
    const token = tokenOverride !== null
        ? tokenOverride
        : ((await AsyncStorage.getItem('@pc_token'))?.trim() || '');

    if (!token) {
        return fetch(url, options);
    }

    const finalUrl = encryptUrlQuery(url, token);
    const extra = { ...(options.headers || {}), 'X-Encrypted': '1' };
    let body = options.body;

    if (typeof body === 'string' && body.length > 0) {
        body = JSON.stringify({ enc: encryptStringToBase64(token, body) });
        if (!extra['Content-Type'] && !extra['content-type']) {
            extra['Content-Type'] = 'application/json';
        }
    }

    const headers = getAuthHeaders(token, extra);
    const res = await fetch(finalUrl, { ...options, headers, body });

    if (res.headers?.get?.('X-Encrypted') === '1') {
        const envelope = await res.json();
        const decryptedText = decryptBase64ToString(token, envelope.enc);
        return {
            ok: res.ok,
            status: res.status,
            headers: res.headers,
            text: async () => decryptedText,
            json: async () => JSON.parse(decryptedText),
        };
    }

    return res;
}

export function parseQrConnectionData(raw) {
    const trimmed = (raw || '').trim();
    if (!trimmed) return null;

    const scheme = ['deskpanel://', 'pckontrol://'].find((s) => trimmed.toLowerCase().startsWith(s));
    if (scheme) {
        try {
            const withoutScheme = trimmed.slice(scheme.length);
            const [hostPort, queryStr = ''] = withoutScheme.split('?');
            const parts = hostPort.split(':');
            if (parts.length !== 2 || !parts[0].includes('.')) return null;

            const params = new URLSearchParams(queryStr);
            return {
                ip: parts[0].trim(),
                port: parts[1].trim(),
                token: (params.get('token') || '').trim(),
            };
        } catch {
            return null;
        }
    }

    const parts = trimmed.split(':');
    if (parts.length === 2 && parts[0].includes('.')) {
        return {
            ip: parts[0].trim(),
            port: parts[1].trim(),
            token: '',
        };
    }

    return null;
}
