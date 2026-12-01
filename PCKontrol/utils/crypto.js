// Pure-JS SHA-256, HMAC-SHA256, and AES-256-CTR (Encrypt-then-MAC) for React Native / Hermes.

const K = new Uint32Array([
    0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
    0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
    0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
    0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
    0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
    0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
    0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
    0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
]);

export function utf8ToBytes(str) {
    const bytes = [];
    for (let i = 0; i < str.length; i++) {
        let c = str.charCodeAt(i);
        if (c < 0x80) {
            bytes.push(c);
        } else if (c < 0x800) {
            bytes.push(0xc0 | (c >> 6), 0x80 | (c & 0x3f));
        } else if (c >= 0xd800 && c <= 0xdbff && i + 1 < str.length) {
            const c2 = str.charCodeAt(++i);
            const cp = 0x10000 + (((c & 0x3ff) << 10) | (c2 & 0x3ff));
            bytes.push(
                0xf0 | (cp >> 18),
                0x80 | ((cp >> 12) & 0x3f),
                0x80 | ((cp >> 6) & 0x3f),
                0x80 | (cp & 0x3f)
            );
        } else {
            bytes.push(0xe0 | (c >> 12), 0x80 | ((c >> 6) & 0x3f), 0x80 | (c & 0x3f));
        }
    }
    return new Uint8Array(bytes);
}

export function bytesToUtf8(bytes) {
    let out = '';
    for (let i = 0; i < bytes.length; ) {
        const b0 = bytes[i++];
        if (b0 < 0x80) {
            out += String.fromCharCode(b0);
        } else if ((b0 & 0xe0) === 0xc0) {
            const b1 = bytes[i++] & 0x3f;
            out += String.fromCharCode(((b0 & 0x1f) << 6) | b1);
        } else if ((b0 & 0xf0) === 0xe0) {
            const b1 = bytes[i++] & 0x3f;
            const b2 = bytes[i++] & 0x3f;
            out += String.fromCharCode(((b0 & 0x0f) << 12) | (b1 << 6) | b2);
        } else {
            const b1 = bytes[i++] & 0x3f;
            const b2 = bytes[i++] & 0x3f;
            const b3 = bytes[i++] & 0x3f;
            const cp = (((b0 & 0x07) << 18) | (b1 << 12) | (b2 << 6) | b3) - 0x10000;
            out += String.fromCharCode(0xd800 + (cp >> 10), 0xdc00 + (cp & 0x3ff));
        }
    }
    return out;
}

function rotr(x, n) {
    return (x >>> n) | (x << (32 - n));
}

function sha256Bytes(msgBytes) {
    const bitLen = msgBytes.length * 8;
    const paddedLen = Math.ceil((msgBytes.length + 9) / 64) * 64;
    const padded = new Uint8Array(paddedLen);
    padded.set(msgBytes);
    padded[msgBytes.length] = 0x80;

    const view = new DataView(padded.buffer);
    view.setUint32(paddedLen - 8, Math.floor(bitLen / 0x100000000), false);
    view.setUint32(paddedLen - 4, bitLen >>> 0, false);

    let h0 = 0x6a09e667, h1 = 0xbb67ae85, h2 = 0x3c6ef372, h3 = 0xa54ff53a;
    let h4 = 0x510e527f, h5 = 0x9b05688c, h6 = 0x1f83d9ab, h7 = 0x5be0cd19;

    const w = new Uint32Array(64);
    for (let offset = 0; offset < paddedLen; offset += 64) {
        for (let i = 0; i < 16; i++) {
            w[i] = view.getUint32(offset + i * 4, false);
        }
        for (let i = 16; i < 64; i++) {
            const s0 = rotr(w[i - 15], 7) ^ rotr(w[i - 15], 18) ^ (w[i - 15] >>> 3);
            const s1 = rotr(w[i - 2], 17) ^ rotr(w[i - 2], 19) ^ (w[i - 2] >>> 10);
            w[i] = (w[i - 16] + s0 + w[i - 7] + s1) >>> 0;
        }

        let a = h0, b = h1, c = h2, d = h3, e = h4, f = h5, g = h6, h = h7;
        for (let i = 0; i < 64; i++) {
            const S1 = rotr(e, 6) ^ rotr(e, 11) ^ rotr(e, 25);
            const ch = (e & f) ^ (~e & g);
            const temp1 = (h + S1 + ch + K[i] + w[i]) >>> 0;
            const S0 = rotr(a, 2) ^ rotr(a, 13) ^ rotr(a, 22);
            const maj = (a & b) ^ (a & c) ^ (b & c);
            const temp2 = (S0 + maj) >>> 0;

            h = g; g = f; f = e; e = (d + temp1) >>> 0;
            d = c; c = b; b = a; a = (temp1 + temp2) >>> 0;
        }

        h0 = (h0 + a) >>> 0; h1 = (h1 + b) >>> 0; h2 = (h2 + c) >>> 0; h3 = (h3 + d) >>> 0;
        h4 = (h4 + e) >>> 0; h5 = (h5 + f) >>> 0; h6 = (h6 + g) >>> 0; h7 = (h7 + h) >>> 0;
    }

    const out = new Uint8Array(32);
    const outView = new DataView(out.buffer);
    [h0, h1, h2, h3, h4, h5, h6, h7].forEach((val, idx) => outView.setUint32(idx * 4, val, false));
    return out;
}

export function hmacSha256Bytes(keyBytes, msgBytes) {
    let kBytes = keyBytes;
    if (kBytes.length > 64) {
        kBytes = sha256Bytes(kBytes);
    }

    const oKeyPad = new Uint8Array(64);
    const iKeyPad = new Uint8Array(64);
    for (let i = 0; i < 64; i++) {
        const k = i < kBytes.length ? kBytes[i] : 0;
        oKeyPad[i] = k ^ 0x5c;
        iKeyPad[i] = k ^ 0x36;
    }

    const inner = new Uint8Array(64 + msgBytes.length);
    inner.set(iKeyPad);
    inner.set(msgBytes, 64);
    const innerHash = sha256Bytes(inner);

    const outer = new Uint8Array(64 + 32);
    outer.set(oKeyPad);
    outer.set(innerHash, 64);
    return sha256Bytes(outer);
}

export function hmacSha256Hex(keyStr, messageStr) {
    const digest = hmacSha256Bytes(utf8ToBytes(keyStr), utf8ToBytes(messageStr));
    let hex = '';
    for (let i = 0; i < digest.length; i++) {
        hex += digest[i].toString(16).padStart(2, '0');
    }
    return hex;
}

// ── AES-256 Block Cipher + CTR Mode (FIPS 197) ───────────────────────────────
const SBOX = new Uint8Array([
    0x63,0x7c,0x77,0x7b,0xf2,0x6b,0x6f,0xc5,0x30,0x01,0x67,0x2b,0xfe,0xd7,0xab,0x76,
    0xca,0x82,0xc9,0x7d,0xfa,0x59,0x47,0xf0,0xad,0xd4,0xa2,0xaf,0x9c,0xa4,0x72,0xc0,
    0xb7,0xfd,0x93,0x26,0x36,0x3f,0xf7,0xcc,0x34,0xa5,0xe5,0xf1,0x71,0xd8,0x31,0x15,
    0x04,0xc7,0x23,0xc3,0x18,0x96,0x05,0x9a,0x07,0x12,0x80,0xe2,0xeb,0x27,0xb2,0x75,
    0x09,0x83,0x2c,0x1a,0x1b,0x6e,0x5a,0xa0,0x52,0x3b,0xd6,0xb3,0x29,0xe3,0x2f,0x84,
    0x53,0xd1,0x00,0xed,0x20,0xfc,0xb1,0x5b,0x6a,0xcb,0xbe,0x39,0x4a,0x4c,0x58,0xcf,
    0xd0,0xef,0xaa,0xfb,0x43,0x4d,0x33,0x85,0x45,0xf9,0x02,0x7f,0x50,0x3c,0x9f,0xa8,
    0x51,0xa3,0x40,0x8f,0x92,0x9d,0x38,0xf5,0xbc,0xb6,0xda,0x21,0x10,0xff,0xf3,0xd2,
    0xcd,0x0c,0x13,0xec,0x5f,0x97,0x44,0x17,0xc4,0xa7,0x7e,0x3d,0x64,0x5d,0x19,0x73,
    0x60,0x81,0x4f,0xdc,0x22,0x2a,0x90,0x88,0x46,0xee,0xb8,0x14,0xde,0x5e,0x0b,0xdb,
    0xe0,0x32,0x3a,0x0a,0x49,0x06,0x24,0x5c,0xc2,0xd3,0xac,0x62,0x91,0x95,0xe4,0x79,
    0xe7,0xc8,0x37,0x6d,0x8d,0xd5,0x4e,0xa9,0x6c,0x56,0xf4,0xea,0x65,0x7a,0xae,0x08,
    0xba,0x78,0x25,0x2e,0x1c,0xa6,0xb4,0xc6,0xe8,0xdd,0x74,0x1f,0x4b,0xbd,0x8b,0x8a,
    0x70,0x3e,0xb5,0x66,0x48,0x03,0xf6,0x0e,0x61,0x35,0x57,0xb9,0x86,0xc1,0x1d,0x9e,
    0xe1,0xf8,0x98,0x11,0x69,0xd9,0x8e,0x94,0x9b,0x1e,0x87,0xe9,0xce,0x55,0x28,0xdf,
    0x8c,0xa1,0x89,0x0d,0xbf,0xe6,0x42,0x68,0x41,0x99,0x2d,0x0f,0xb0,0x54,0xbb,0x16,
]);

const RCON = [0x01, 0x02, 0x04, 0x08, 0x10, 0x20, 0x40, 0x80, 0x1b, 0x36];

function aes256ExpandKey(key32) {
    const w = new Uint8Array(240); // 60 * 4 bytes (14 rounds + 1)
    w.set(key32);
    let bytesGenerated = 32;
    let rconIter = 0;
    const temp = new Uint8Array(4);

    while (bytesGenerated < 240) {
        for (let i = 0; i < 4; i++) temp[i] = w[bytesGenerated - 4 + i];
        if (bytesGenerated % 32 === 0) {
            const t = temp[0];
            temp[0] = SBOX[temp[1]] ^ RCON[rconIter++];
            temp[1] = SBOX[temp[2]];
            temp[2] = SBOX[temp[3]];
            temp[3] = SBOX[t];
        } else if (bytesGenerated % 32 === 16) {
            for (let i = 0; i < 4; i++) temp[i] = SBOX[temp[i]];
        }
        for (let i = 0; i < 4; i++) {
            w[bytesGenerated] = w[bytesGenerated - 32] ^ temp[i];
            bytesGenerated++;
        }
    }
    return w;
}

function xtime(a) {
    return ((a << 1) ^ ((a & 0x80) ? 0x1b : 0)) & 0xff;
}

function aes256EncryptBlock(input16, roundKeys) {
    const s = new Uint8Array(input16);
    for (let i = 0; i < 16; i++) s[i] ^= roundKeys[i];

    for (let round = 1; round <= 14; round++) {
        // SubBytes
        for (let i = 0; i < 16; i++) s[i] = SBOX[s[i]];

        // ShiftRows
        let t = s[1]; s[1] = s[5]; s[5] = s[9]; s[9] = s[13]; s[13] = t;
        t = s[2]; s[2] = s[10]; s[10] = t;
        t = s[6]; s[6] = s[14]; s[14] = t;
        t = s[15]; s[15] = s[11]; s[11] = s[7]; s[7] = s[3]; s[3] = t;

        // MixColumns (skip in final round)
        if (round < 14) {
            for (let c = 0; c < 4; c++) {
                const i = c * 4;
                const a0 = s[i], a1 = s[i + 1], a2 = s[i + 2], a3 = s[i + 3];
                const u = a0 ^ a1 ^ a2 ^ a3;
                s[i] = a0 ^ u ^ xtime(a0 ^ a1);
                s[i + 1] = a1 ^ u ^ xtime(a1 ^ a2);
                s[i + 2] = a2 ^ u ^ xtime(a2 ^ a3);
                s[i + 3] = a3 ^ u ^ xtime(a3 ^ a0);
            }
        }

        // AddRoundKey
        const rkOff = round * 16;
        for (let i = 0; i < 16; i++) s[i] ^= roundKeys[rkOff + i];
    }
    return s;
}

function aes256CtrXor(key32, iv16, dataBytes) {
    const roundKeys = aes256ExpandKey(key32);
    const counter = new Uint8Array(iv16);
    const out = new Uint8Array(dataBytes.length);

    for (let offset = 0; offset < dataBytes.length; offset += 16) {
        const keystream = aes256EncryptBlock(counter, roundKeys);
        const blockLen = Math.min(16, dataBytes.length - offset);
        for (let i = 0; i < blockLen; i++) {
            out[offset + i] = dataBytes[offset + i] ^ keystream[i];
        }
        // Increment big-endian 128-bit counter
        for (let i = 15; i >= 0; i--) {
            if (++counter[i] !== 0) break;
        }
    }
    return out;
}

const B64_CHARS = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

export function bytesToBase64(bytes) {
    let out = '';
    for (let i = 0; i < bytes.length; i += 3) {
        const b0 = bytes[i];
        const b1 = i + 1 < bytes.length ? bytes[i + 1] : 0;
        const b2 = i + 2 < bytes.length ? bytes[i + 2] : 0;
        out += B64_CHARS[b0 >> 2];
        out += B64_CHARS[((b0 & 3) << 4) | (b1 >> 4)];
        out += i + 1 < bytes.length ? B64_CHARS[((b1 & 15) << 2) | (b2 >> 6)] : '=';
        out += i + 2 < bytes.length ? B64_CHARS[b2 & 63] : '=';
    }
    return out;
}

export function base64ToBytes(b64) {
    const clean = b64.replace(/[^A-Za-z0-9+/=]/g, '');
    const out = [];
    for (let i = 0; i < clean.length; i += 4) {
        const c0 = B64_CHARS.indexOf(clean[i]);
        const c1 = B64_CHARS.indexOf(clean[i + 1]);
        const c2 = clean[i + 2] === '=' ? -1 : B64_CHARS.indexOf(clean[i + 2]);
        const c3 = clean[i + 3] === '=' ? -1 : B64_CHARS.indexOf(clean[i + 3]);

        out.push((c0 << 2) | (c1 >> 4));
        if (c2 !== -1) out.push(((c1 & 15) << 4) | (c2 >> 2));
        if (c3 !== -1) out.push(((c2 & 3) << 6) | c3);
    }
    return new Uint8Array(out);
}

function randomBytes16() {
    const iv = new Uint8Array(16);
    if (typeof globalThis.crypto?.getRandomValues === 'function') {
        globalThis.crypto.getRandomValues(iv);
        return iv;
    }
    // Fallback PRNG mixed with high-res timestamp
    const seed = utf8ToBytes(`${Date.now()}:${Math.random()}:${Math.random()}`);
    const h = sha256Bytes(seed);
    iv.set(h.subarray(0, 16));
    return iv;
}

function deriveKeys(token) {
    const encKey = sha256Bytes(utf8ToBytes(`enc:${token}`));
    const macKey = sha256Bytes(utf8ToBytes(`mac:${token}`));
    return { encKey, macKey };
}

export function encryptBytes(token, plainBytes) {
    const { encKey, macKey } = deriveKeys(token);
    const iv = randomBytes16();
    const cipher = aes256CtrXor(encKey, iv, plainBytes);

    const ivAndCipher = new Uint8Array(16 + cipher.length);
    ivAndCipher.set(iv, 0);
    ivAndCipher.set(cipher, 16);

    const tag = hmacSha256Bytes(macKey, ivAndCipher);
    const envelope = new Uint8Array(ivAndCipher.length + 32);
    envelope.set(ivAndCipher, 0);
    envelope.set(tag, ivAndCipher.length);
    return envelope;
}

export function decryptBytes(token, envelopeBytes) {
    if (!envelopeBytes || envelopeBytes.length < 48) {
        throw new Error('Invalid encrypted payload');
    }
    const { encKey, macKey } = deriveKeys(token);
    const ivAndCipher = envelopeBytes.subarray(0, envelopeBytes.length - 32);
    const tag = envelopeBytes.subarray(envelopeBytes.length - 32);

    const expectedTag = hmacSha256Bytes(macKey, ivAndCipher);
    let diff = 0;
    for (let i = 0; i < 32; i++) {
        diff |= tag[i] ^ expectedTag[i];
    }
    if (diff !== 0) {
        throw new Error('Payload authentication failed');
    }

    const iv = ivAndCipher.subarray(0, 16);
    const cipher = ivAndCipher.subarray(16);
    return aes256CtrXor(encKey, iv, cipher);
}

export function encryptStringToBase64(token, plaintext) {
    return bytesToBase64(encryptBytes(token, utf8ToBytes(plaintext)));
}

export function decryptBase64ToString(token, b64) {
    return bytesToUtf8(decryptBytes(token, base64ToBytes(b64)));
}
