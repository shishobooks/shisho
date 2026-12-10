import nodeCrypto from "node:crypto";
import { runInNewContext } from "node:vm";
import zlib from "node:zlib";

import { beforeAll, describe, expect, it } from "vitest";

import type { RSAKeyPair } from "../index";
import { createMockShisho } from "../testing/index.ts";

// These mirror pkg/plugins/hostapi_crypto_test.go and
// hostapi_compress_test.go, so the mock and the server agree on output,
// options, and errors.

const shisho = createMockShisho();

function bufferOf(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(
    bytes.byteOffset,
    bytes.byteOffset + bytes.byteLength,
  ) as ArrayBuffer;
}

function hex(data: ArrayBuffer): string {
  return Buffer.from(data).toString("hex");
}

function fromHex(value: string): ArrayBuffer {
  return bufferOf(Buffer.from(value, "hex"));
}

function fromBase64(value: string): ArrayBuffer {
  return bufferOf(Buffer.from(value, "base64"));
}

function utf8(value: string): ArrayBuffer {
  return bufferOf(Buffer.from(value, "utf8"));
}

function text(data: ArrayBuffer): string {
  return Buffer.from(data).toString("utf8");
}

function repeat(byte: number, length: number): ArrayBuffer {
  return bufferOf(new Uint8Array(length).fill(byte));
}

describe("createMockShisho crypto.hash", () => {
  it.each([
    ["md5", "900150983cd24fb0d6963f7d28e17f72"],
    ["sha1", "a9993e364706816aba3e25717850c26c9cd0d89d"],
    [
      "sha256",
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    ],
    [
      "sha512",
      "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f",
    ],
    ["crc32", "352441c2"],
  ] as const)("hashes abc with %s", (algorithm, want) => {
    expect(hex(shisho.crypto.hash(algorithm, utf8("abc")))).toBe(want);
  });

  it("throws on bad arguments like the server", () => {
    expect(() => shisho.crypto.hash("sha3" as never, utf8("abc"))).toThrow(
      'shisho.crypto.hash: unknown algorithm "sha3"',
    );
    expect(() => shisho.crypto.hash("sha256", "text" as never)).toThrow(
      "shisho.crypto.hash: data must be an ArrayBuffer",
    );
    expect(() =>
      shisho.crypto.hash("sha256", new Uint8Array(3) as never),
    ).toThrow("shisho.crypto.hash: data must be an ArrayBuffer");
  });
});

describe("createMockShisho crypto.hmac", () => {
  // RFC 2202 and RFC 4231 test case 2.
  it.each([
    ["md5", "750c783e6ab0b503eaa86e310a5db738"],
    ["sha1", "effcdf6ae5eb2fa2d27416d5f184df9c259a7c79"],
    [
      "sha256",
      "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843",
    ],
    [
      "sha512",
      "164b7a7bfcf819e2e395fbe73b56e0a387bd64222e831fd610270cd7ea2505549758bf75c05a994a6d034f65f8f0e6fdcaeab1a34d4a6b4b636e070a38bce737",
    ],
  ] as const)("matches the RFC vector for %s", (algorithm, want) => {
    const out = shisho.crypto.hmac(
      algorithm,
      utf8("Jefe"),
      utf8("what do ya want for nothing?"),
    );
    expect(hex(out)).toBe(want);
  });

  it("throws on bad arguments like the server", () => {
    expect(() =>
      shisho.crypto.hmac("crc32" as never, utf8("k"), utf8("d")),
    ).toThrow('shisho.crypto.hmac: unknown algorithm "crc32"');
    expect(() =>
      shisho.crypto.hmac("sha256", "key" as never, utf8("d")),
    ).toThrow("shisho.crypto.hmac: key must be an ArrayBuffer");
  });
});

describe("createMockShisho crypto.randomBytes", () => {
  it("returns the requested number of bytes", () => {
    expect(shisho.crypto.randomBytes(0).byteLength).toBe(0);
    expect(shisho.crypto.randomBytes(32).byteLength).toBe(32);
    expect(shisho.crypto.randomBytes(65536).byteLength).toBe(65536);
  });

  it.each([-1, 1.5, 65537, null, "8"])("refuses %s", (length) => {
    expect(() => shisho.crypto.randomBytes(length as never)).toThrow(
      "shisho.crypto.randomBytes: length must be an integer from 0 to 65536",
    );
  });
});

describe("createMockShisho crypto.aes", () => {
  const nistKey = "2b7e151628aed2a6abf7158809cf4f3c";
  const nistBlock = "6bc1bee22e409f96e93d7e117393172a";

  it.each([
    {
      name: "cbc 128 no padding",
      mode: "cbc",
      key: nistKey,
      iv: "000102030405060708090a0b0c0d0e0f",
      plaintext: nistBlock,
      options: { padding: false },
      ciphertext: "7649abac8119b246cee98e9b12e9197d",
    },
    {
      name: "ecb 128 no padding",
      mode: "ecb",
      key: nistKey,
      iv: null,
      plaintext: nistBlock,
      options: { padding: false },
      ciphertext: "3ad77bb40d7a3660a89ecaf32466ef97",
    },
    {
      name: "ecb 256 no padding",
      mode: "ecb",
      key: "603deb1015ca71be2b73aef0857d77811f352c073b6108d72d9810a30914dff4",
      iv: null,
      plaintext: nistBlock,
      options: { padding: false },
      ciphertext: "f3eed1bdb5d2a03c064b5a7e3db181f8",
    },
    {
      name: "cbc 128 padded",
      mode: "cbc",
      key: nistKey,
      iv: "000102030405060708090a0b0c0d0e0f",
      plaintext: "616263",
      options: undefined,
      ciphertext: "f327e7290b9b923d29d949db2c9f75cc",
    },
    {
      name: "ecb 128 padded",
      mode: "ecb",
      key: nistKey,
      iv: null,
      plaintext: "616263",
      options: { padding: true },
      ciphertext: "0da7d34a2c0c32bd408e96dbd66f3ffe",
    },
    {
      name: "gcm 128",
      mode: "gcm",
      key: "00000000000000000000000000000000",
      iv: "000000000000000000000000",
      plaintext: "00000000000000000000000000000000",
      options: undefined,
      ciphertext:
        "0388dace60b6a392f328c2b971b2fe78ab6e47d42cec13bdf53a67b21257bddf",
    },
    {
      name: "gcm 128 with additional data",
      mode: "gcm",
      key: "feffe9928665731c6d6a8f9467308308",
      iv: "cafebabefacedbaddecaf888",
      plaintext:
        "d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a721c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b39",
      options: {
        additionalData: fromHex("feedfacedeadbeeffeedfacedeadbeefabaddad2"),
      },
      ciphertext:
        "42831ec2217774244b7221b784d0d49ce3aa212f2c02a4e035c17e2329aca12e21d514b25466931c7d8f6a5aac84aa051ba30b396a0aac973d58e091" +
        "5bc94fbc3221a5db94fae95ae7121a47",
    },
  ] as const)("matches the known answer for $name", (tt) => {
    const iv = tt.iv === null ? null : fromHex(tt.iv);
    const encrypted = shisho.crypto.aes.encrypt(
      tt.mode,
      fromHex(tt.key),
      iv,
      fromHex(tt.plaintext),
      tt.options,
    );
    expect(hex(encrypted)).toBe(tt.ciphertext);
    const decrypted = shisho.crypto.aes.decrypt(
      tt.mode,
      fromHex(tt.key),
      iv,
      fromHex(tt.ciphertext),
      tt.options,
    );
    expect(hex(decrypted)).toBe(tt.plaintext);
  });

  for (const mode of ["cbc", "ecb", "gcm"] as const) {
    for (const keySize of [16, 24, 32]) {
      it(`round trips ${mode} with a ${keySize}-byte key`, () => {
        const key = repeat(7, keySize);
        const iv =
          mode === "cbc"
            ? repeat(1, 16)
            : mode === "gcm"
              ? repeat(1, 12)
              : null;
        const message = "shisho round trip, not a block multiple";
        const enc = shisho.crypto.aes.encrypt(mode, key, iv, utf8(message));
        expect(text(shisho.crypto.aes.decrypt(mode, key, iv, enc))).toBe(
          message,
        );
      });
    }
  }

  it("does not change its input", () => {
    const plain = utf8("sixteen byte msg");
    const before = hex(plain);
    const key = repeat(7, 16);
    const iv = repeat(1, 16);
    shisho.crypto.aes.encrypt("cbc", key, iv, plain, { padding: false });
    shisho.crypto.aes.decrypt("cbc", key, iv, plain, { padding: false });
    shisho.crypto.aes.encrypt("ecb", key, null, plain, { padding: false });
    shisho.crypto.aes.decrypt("ecb", key, null, plain, { padding: false });
    shisho.crypto.rc4.encrypt(key, plain);
    expect(hex(plain)).toBe(before);
  });

  describe("errors", () => {
    const key = repeat(7, 16);
    const shortKey = utf8("short");
    const iv16 = repeat(1, 16);
    const iv12 = repeat(1, 12);
    // block decrypts under key and iv16 to sixteen zero bytes, and a last
    // byte of zero is never valid PKCS#7 padding.
    const cipher = nodeCrypto.createCipheriv(
      "aes-128-cbc",
      Buffer.from(key),
      Buffer.from(iv16),
    );
    cipher.setAutoPadding(false);
    const block = bufferOf(
      Buffer.concat([cipher.update(Buffer.alloc(16)), cipher.final()]),
    );
    const odd = utf8("seven b");
    const pad17 = bufferOf(new Uint8Array([...Array(15).fill(0x61), 17]));
    const padMixed = bufferOf(
      new Uint8Array([...Array(13).fill(0x61), 3, 2, 3]),
    );
    const aes = shisho.crypto.aes;

    it.each([
      [
        "wrong key length",
        () => aes.decrypt("cbc", shortKey, iv16, block),
        "shisho.crypto.aes.decrypt: key must be 16, 24, or 32 bytes, got 5",
      ],
      [
        "wrong iv length",
        () => aes.encrypt("cbc", key, shortKey, block),
        "shisho.crypto.aes.encrypt: iv must be 16 bytes for cbc, got 5",
      ],
      [
        "missing iv",
        () => aes.encrypt("cbc", key, null, block),
        "shisho.crypto.aes.encrypt: iv must be 16 bytes for cbc, got 0",
      ],
      [
        "unknown mode",
        () => aes.encrypt("ctr" as never, key, iv16, block),
        'shisho.crypto.aes.encrypt: unknown mode "ctr" (use cbc, ecb, or gcm)',
      ],
      [
        "bad padding",
        () => aes.decrypt("cbc", key, iv16, block),
        "shisho.crypto.aes.decrypt: bad padding",
      ],
      [
        "padding length past a block",
        () =>
          aes.decrypt(
            "ecb",
            key,
            null,
            aes.encrypt("ecb", key, null, pad17, { padding: false }),
          ),
        "shisho.crypto.aes.decrypt: bad padding",
      ],
      [
        "padding bytes that disagree",
        () =>
          aes.decrypt(
            "ecb",
            key,
            null,
            aes.encrypt("ecb", key, null, padMixed, { padding: false }),
          ),
        "shisho.crypto.aes.decrypt: bad padding",
      ],
      [
        "not a block multiple without padding",
        () => aes.encrypt("ecb", key, null, odd, { padding: false }),
        "shisho.crypto.aes.encrypt: data must be a multiple of 16 bytes when padding is off, got 7",
      ],
      [
        "ciphertext not a block multiple",
        () => aes.decrypt("ecb", key, null, odd),
        "shisho.crypto.aes.decrypt: data must be a multiple of 16 bytes, got 7",
      ],
      [
        "failed gcm tag",
        () => {
          const enc = aes.encrypt("gcm", key, iv12, block);
          new Uint8Array(enc)[0] ^= 1;
          return aes.decrypt("gcm", key, iv12, enc);
        },
        "shisho.crypto.aes.decrypt: authentication failed",
      ],
      [
        "gcm additional data mismatch",
        () =>
          aes.decrypt(
            "gcm",
            key,
            iv12,
            aes.encrypt("gcm", key, iv12, block, { additionalData: odd }),
          ),
        "shisho.crypto.aes.decrypt: authentication failed",
      ],
      [
        "gcm data shorter than the tag",
        () => aes.decrypt("gcm", key, iv12, odd),
        "shisho.crypto.aes.decrypt: authentication failed",
      ],
      [
        "data not an ArrayBuffer",
        () => aes.encrypt("cbc", key, iv16, "text" as never),
        "shisho.crypto.aes.encrypt: data must be an ArrayBuffer",
      ],
    ])("%s", (_name, run, wantErr) => {
      expect(run).toThrow(wantErr);
    });
  });
});

describe("createMockShisho crypto.rc4", () => {
  // Known answers from the original RC4 test vectors.
  it.each([
    ["Key", "Plaintext", "bbf316e8d940af0ad3"],
    ["Wiki", "pedia", "1021bf0420"],
    ["Secret", "Attack at dawn", "45a01f645fc35b383552544b9bf5"],
  ])("encrypts with key %s", (key, plaintext, ciphertext) => {
    expect(hex(shisho.crypto.rc4.encrypt(utf8(key), utf8(plaintext)))).toBe(
      ciphertext,
    );
    expect(
      text(shisho.crypto.rc4.decrypt(utf8(key), fromHex(ciphertext))),
    ).toBe(plaintext);
  });

  it("refuses a key outside 1 to 256 bytes", () => {
    expect(() =>
      shisho.crypto.rc4.encrypt(new ArrayBuffer(0), utf8("data")),
    ).toThrow("shisho.crypto.rc4.encrypt: key must be 1 to 256 bytes, got 0");
    expect(() =>
      shisho.crypto.rc4.decrypt(new ArrayBuffer(257), utf8("data")),
    ).toThrow("shisho.crypto.rc4.decrypt: key must be 1 to 256 bytes, got 257");
  });
});

describe("createMockShisho crypto.pc1", () => {
  // Known answers from the reference implementation of the Pukall cipher,
  // shared with TestCryptoPC1.
  it.each([
    [
      "00102030405060708090a0b0c0d0e0f0",
      "The Gift of the Magi",
      "5b552890d76d2203ebd91f9a9c47a3060eda50bb",
    ],
    [
      "30313233343536373839616263646566",
      "Attack at dawn",
      "df570cd585e86573b7176db90e71",
    ],
  ])("encrypts with key %s", (key, plaintext, ciphertext) => {
    expect(hex(shisho.crypto.pc1.encrypt(fromHex(key), utf8(plaintext)))).toBe(
      ciphertext,
    );
    expect(
      text(shisho.crypto.pc1.decrypt(fromHex(key), fromHex(ciphertext))),
    ).toBe(plaintext);
  });

  it("refuses a key that isn't 16 bytes", () => {
    expect(() =>
      shisho.crypto.pc1.decrypt(new ArrayBuffer(8), utf8("data")),
    ).toThrow("shisho.crypto.pc1.decrypt: key must be 16 bytes, got 8");
  });
});

describe("createMockShisho crypto.rsa", () => {
  // A 1024-bit PKCS#1 key and outputs made with it by Go's crypto/rsa, the
  // server's implementation.
  const goKey = fromBase64(
    "MIICWwIBAAKBgQC/Ih2rNDwc61VBfkNdWtF+MorwYxjweeAv0PwsqSBfYqEGGimvRL9nFva7P2oegTwj7Wv8hf7tiN0hZ47bx6Qlylrrf4bm79yGhn9wIB5jxj8K168jotuotDKYmJ/3kZz/KOSFK/rgjDoPzxrScQbc/bKmjsRJRBnUnAK6OxcjwwIDAQABAoGAI3lN/14JACcPYkHwd82ozx7LWbVSxiMgoE9N1m4nY3y3PR4y+WQtkBEbhwJMjE/ZHSPuJGasO2LpA8+oHJNvm/+R0v7mi8Xgf+7VP6p5H6784oTGZ0WDNDyTFg6aNGwtKjfpI3I5MZ4fVujGMPjV4CM8OwfXRCj3+PerkYHiT/0CQQDwBbid6BKSRJHli+ro2XfXqUKYSHZknW9rd1RalV4tkVK29LRpLhwmAAlAYTHp85UgBdz/BelVcXORW5infVIdAkEAy9tDmR016FZeMPrKv8VtvrEx+3bhsWZgGUERQMhP/k37qavOdZEHou+4UzQKDfn+a+vGLpjRLc4goCVar/xnXwJAAJFS5XS2DoiA+9T/4jsZcHYjBS8usIA60js/BNPTnDH6yxn7D0CfqmtXmkJgltgPozrAUg4WhjA1gMOBseu29QJASL/rE81U26FW4+vcRyvRyme6Cp+WU5TRXrHV0mSqB3sVAKwLdfFX5FHgWfEMVYiNvz3Y7/AhVlNlWUF7Z6qPyQJAftD2KYdF1N5hYZJiVkYYQnvofAY9MkQrwH/t8d3FrPWMvR4zxB8mHLypSpUMHiV7D+Ac7n8TNSENmUb+V+JAwg==",
  );
  // OAEP with SHA-256 and MGF1 with SHA-1, as Java's
  // OAEPWithSHA-256AndMGF1Padding does.
  const goOAEPSHA1MGF = fromBase64(
    "JecDlr7zkqmB1FRNNkV7w91kzAFmL53poVXPMq1HS8TYX3ygveMgCJpeULZjLQg+fOSdtqPf7SeHknKcXRHAqaSMURXv48KK7x/3vgCPxBLBfmZ7zJ+JYJTStnQmZ1xUJEHgRFpAtgtAaEzRcYLXqTfiWrgN+EAcLHDrrvumEZc=",
  );
  const goPKCS1v15 = fromBase64(
    "d859CEGti5of5AiPhrK27vLBtVFnRfBCdlSgiJfQ4ubvJbqrxVqm97FHdR9qxNm5i8doxMsyVjCi5uagHnkA8XnO2SoCauBY2j1r81tAOMm18Wc1Hjs8AA7W4Ny15JGr2XqpSIRkjQXimVrCqhCF10/xJf3youPDm9r74X7ryQQ=",
  );
  // PSS over SHA-256 with the longest salt the key allows.
  const goPSSMaxSalt = fromBase64(
    "dVD6pderpH9QWWT+NEnUX+bQcVZKBiXXY5fsYTqhu1YesZglCsEzHtYPHaId7ORqjS3l0OF/LB+C6MAwJFl7fmvdvO5EcyghSxBWsgSBHD21ytAbmr7Y3U5pOucP8aS8WlAjq+K57KgkSsFJGvJEgzI2NGSlwq/bBWwUdcvmpWY=",
  );
  // PKCS#1 v1.5 signatures are deterministic, so this is a known answer.
  const goPKCS1v15Sig = fromBase64(
    "EeEOaGoc5XRVYOgL1tQs4yHds9XQ4+EIJtVVZwDFJCTkeJ+qSXBazd+RDQ7xf3kwRoqkbDM4jt0FPpqb5L5Kq4O42CWj0A6fTLxZaw/XN5YaxNKS7SixAzx0GyUusOMZC52weYgqUxhBpNh8wWcWyqx5XbmP6AWipDOLjzP22co=",
  );
  const message = utf8("shisho");
  const rsa = shisho.crypto.rsa;
  let pair: RSAKeyPair;
  beforeAll(() => {
    pair = rsa.generateKey(2048);
  });

  it("generates PKCS#8 and SPKI DER keys of the requested size", () => {
    const privateKey = nodeCrypto.createPrivateKey({
      key: Buffer.from(pair.privateKey),
      format: "der",
      type: "pkcs8",
    });
    expect(privateKey.asymmetricKeyType).toBe("rsa");
    expect(privateKey.asymmetricKeyDetails?.modulusLength).toBe(2048);
    const publicKey = nodeCrypto.createPublicKey({
      key: Buffer.from(pair.publicKey),
      format: "der",
      type: "spki",
    });
    expect(
      publicKey
        .export({ format: "der", type: "spki" })
        .equals(
          nodeCrypto
            .createPublicKey(privateKey)
            .export({ format: "der", type: "spki" }),
        ),
    ).toBe(true);
  });

  it("round trips encryption with both paddings and OAEP options", () => {
    for (const padding of ["pkcs1v15", "oaep"] as const) {
      const enc = rsa.encrypt(padding, pair.publicKey, message);
      expect(text(rsa.decrypt(padding, pair.privateKey, enc))).toBe("shisho");
    }
    const opts = { hash: "sha1", label: message } as const;
    const enc = rsa.encrypt("oaep", pair.publicKey, message, opts);
    expect(text(rsa.decrypt("oaep", pair.privateKey, enc, opts))).toBe(
      "shisho",
    );
    expect(() => rsa.decrypt("oaep", pair.privateKey, enc)).toThrow(
      "shisho.crypto.rsa.decrypt: decryption failed",
    );
  });

  it("decrypts what Go encrypted", () => {
    expect(text(rsa.decrypt("pkcs1v15", goKey, goPKCS1v15))).toBe("shisho");
    expect(
      text(rsa.decrypt("oaep", goKey, goOAEPSHA1MGF, { mgfHash: "sha1" })),
    ).toBe("shisho");
    expect(() => rsa.decrypt("oaep", goKey, goOAEPSHA1MGF)).toThrow(
      "shisho.crypto.rsa.decrypt: decryption failed",
    );
  });

  it("encrypts OAEP that Node's OpenSSL decrypts", () => {
    const enc = rsa.encrypt("oaep", pair.publicKey, message, {
      label: utf8("label"),
    });
    const plain = nodeCrypto.privateDecrypt(
      {
        key: nodeCrypto.createPrivateKey({
          key: Buffer.from(pair.privateKey),
          format: "der",
          type: "pkcs8",
        }),
        padding: nodeCrypto.constants.RSA_PKCS1_OAEP_PADDING,
        oaepHash: "sha256",
        oaepLabel: Buffer.from("label"),
      },
      Buffer.from(enc),
    );
    expect(plain.toString()).toBe("shisho");
  });

  it("signs and verifies with every padding and hash", () => {
    const tampered = message.slice(0);
    new Uint8Array(tampered)[0] ^= 1;
    for (const padding of ["pkcs1v15", "pss"] as const) {
      for (const hash of ["sha1", "sha256", "sha512"] as const) {
        const sig = rsa.sign(padding, hash, pair.privateKey, message);
        expect(rsa.verify(padding, hash, pair.publicKey, message, sig)).toBe(
          true,
        );
        expect(rsa.verify(padding, hash, pair.publicKey, tampered, sig)).toBe(
          false,
        );
      }
    }
  });

  it("matches Go's PKCS#1 v1.5 signature and verifies Go's PSS", () => {
    expect(hex(rsa.sign("pkcs1v15", "sha256", goKey, message))).toBe(
      hex(goPKCS1v15Sig),
    );
    // A private key works where a public key is expected, and PSS accepts
    // any salt length.
    expect(rsa.verify("pss", "sha256", goKey, message, goPSSMaxSalt)).toBe(
      true,
    );
  });

  it("signs PSS with a salt as long as the hash", () => {
    const sig = rsa.sign("pss", "sha256", pair.privateKey, message);
    const verifyWithSalt = (saltLength: number) =>
      nodeCrypto.verify(
        "sha256",
        Buffer.from(message),
        {
          key: Buffer.from(pair.publicKey),
          format: "der",
          type: "spki",
          padding: nodeCrypto.constants.RSA_PKCS1_PSS_PADDING,
          saltLength,
        },
        Buffer.from(sig),
      );
    expect(verifyWithSalt(32)).toBe(true);
    expect(verifyWithSalt(20)).toBe(false);
  });

  it("accepts PKCS#1 public keys", () => {
    const pkcs1Public = bufferOf(
      nodeCrypto
        .createPublicKey({
          key: Buffer.from(goKey),
          format: "der",
          type: "pkcs1",
        })
        .export({ format: "der", type: "pkcs1" }),
    );
    const sig = rsa.sign("pss", "sha256", goKey, message);
    expect(rsa.verify("pss", "sha256", pkcs1Public, message, sig)).toBe(true);
  });

  describe("errors", () => {
    const junk = utf8("not a key");
    it.each([
      [
        "malformed private key",
        () => rsa.sign("pss", "sha256", junk, message),
        "shisho.crypto.rsa.sign: privateKey is not an RSA private key in PKCS#1 or PKCS#8 DER",
      ],
      [
        "malformed public key",
        () => rsa.encrypt("oaep", junk, message),
        "shisho.crypto.rsa.encrypt: publicKey is not an RSA key in SPKI, PKCS#1, or PKCS#8 DER",
      ],
      [
        "unknown padding",
        () => rsa.encrypt("none" as never, pair.publicKey, message),
        'shisho.crypto.rsa.encrypt: unknown padding "none" (use pkcs1v15 or oaep)',
      ],
      [
        "unknown signing padding",
        () => rsa.sign("none" as never, "sha256", pair.privateKey, message),
        'shisho.crypto.rsa.sign: unknown padding "none" (use pkcs1v15 or pss)',
      ],
      [
        "unknown hash",
        () => rsa.sign("pss", "sha3" as never, pair.privateKey, message),
        'shisho.crypto.rsa.sign: unknown hash "sha3"',
      ],
      [
        "unknown OAEP hash",
        () =>
          rsa.encrypt("oaep", pair.publicKey, message, {
            mgfHash: "sha3" as never,
          }),
        'shisho.crypto.rsa.encrypt: unknown hash "sha3"',
      ],
      [
        "decryption failure",
        () => rsa.decrypt("oaep", pair.privateKey, junk),
        "shisho.crypto.rsa.decrypt: decryption failed",
      ],
      [
        "pkcs1v15 decryption failure",
        () => rsa.decrypt("pkcs1v15", pair.privateKey, junk),
        "shisho.crypto.rsa.decrypt: decryption failed",
      ],
      [
        "message too long",
        () => rsa.encrypt("oaep", pair.publicKey, new ArrayBuffer(300)),
        "shisho.crypto.rsa.encrypt: crypto/rsa: message too long for RSA key size",
      ],
      [
        "too small",
        () => rsa.generateKey(512),
        "shisho.crypto.rsa.generateKey: bits must be from 1024 to 4096, got 512",
      ],
      [
        "too large",
        () => rsa.generateKey(8192),
        "shisho.crypto.rsa.generateKey: bits must be from 1024 to 4096, got 8192",
      ],
      [
        "string bits",
        () => rsa.generateKey("2048" as never),
        "shisho.crypto.rsa.generateKey: bits must be from 1024 to 4096",
      ],
    ])("%s", (_name, run, wantErr) => {
      expect(run).toThrow(wantErr);
    });

    it("says when Node can't make a key of the size asked for", () => {
      // Go makes a 2049-bit key; Node makes a 2048-bit one.
      expect(() => rsa.generateKey(2049)).toThrow(
        "shisho.crypto.rsa.generateKey: Node made a 2048-bit key instead of 2049; stub generateKey to test this size",
      );
    });

    it("words a hash too long for the key as Go does", () => {
      expect(() => rsa.sign("pss", "sha512", goKey, message)).toThrow(
        "shisho.crypto.rsa.sign: crypto/rsa: message too long for RSA key size",
      );
    });

    it("refuses trailing bytes after a key where Go does", () => {
      const trailing = (data: ArrayBuffer) =>
        bufferOf(Buffer.concat([Buffer.from(data), Buffer.from([0])]));
      // PKCS#1 private keys, SPKI, and PKCS#1 public keys must be one DER
      // value; Go's PKCS#8 parser ignores what follows.
      expect(() => rsa.sign("pss", "sha256", trailing(goKey), message)).toThrow(
        "shisho.crypto.rsa.sign: privateKey is not an RSA private key in PKCS#1 or PKCS#8 DER",
      );
      expect(() =>
        rsa.encrypt("oaep", trailing(pair.publicKey), message),
      ).toThrow(
        "shisho.crypto.rsa.encrypt: publicKey is not an RSA key in SPKI, PKCS#1, or PKCS#8 DER",
      );
      const pkcs1Public = nodeCrypto
        .createPublicKey({
          key: Buffer.from(goKey),
          format: "der",
          type: "pkcs1",
        })
        .export({ format: "der", type: "pkcs1" });
      expect(() =>
        rsa.encrypt("oaep", trailing(bufferOf(pkcs1Public)), message),
      ).toThrow(
        "shisho.crypto.rsa.encrypt: publicKey is not an RSA key in SPKI, PKCS#1, or PKCS#8 DER",
      );
      const sig = rsa.sign(
        "pkcs1v15",
        "sha256",
        trailing(pair.privateKey),
        message,
      );
      expect(
        rsa.verify("pkcs1v15", "sha256", pair.publicKey, message, sig),
      ).toBe(true);
    });

    it("refuses keys shorter than 1024 bits", () => {
      const { privateKey, publicKey } = nodeCrypto.generateKeyPairSync("rsa", {
        modulusLength: 512,
        privateKeyEncoding: { format: "der", type: "pkcs8" },
        publicKeyEncoding: { format: "der", type: "spki" },
      });
      expect(() =>
        rsa.sign("pss", "sha256", bufferOf(privateKey), message),
      ).toThrow(
        "shisho.crypto.rsa.sign: crypto/rsa: 512-bit keys are insecure",
      );
      expect(() => rsa.encrypt("oaep", bufferOf(publicKey), message)).toThrow(
        "shisho.crypto.rsa.encrypt: crypto/rsa: 512-bit keys are insecure",
      );
      expect(
        rsa.verify(
          "pss",
          "sha256",
          bufferOf(publicKey),
          message,
          new ArrayBuffer(64),
        ),
      ).toBe(false);
    });
  });
});

describe("createMockShisho crypto certificates and PKCS#12", () => {
  // A self-signed certificate for CN=shisho and its public key as SPKI.
  const certificate = fromBase64(
    "MIIB3zCCAUigAwIBAgIUHIzi39wkiluiiH7y9eMYJAHsLeowDQYJKoZIhvcNAQELBQAwETEPMA0G" +
      "A1UEAwwGc2hpc2hvMCAXDTI2MTIwNDIyMDUzOVoYDzIxMjYxMTEwMjIwNTM5WjARMQ8wDQYDVQQD" +
      "DAZzaGlzaG8wgZ8wDQYJKoZIhvcNAQEBBQADgY0AMIGJAoGBAKpasKbBHS8vfIDjDkxeKPVjoJt/" +
      "6RRujQa/qRgunXQq8BodNxY4iqaW5hyinLj8l2LEroxUxECdyGNp2H7VidrcJOxJhaVxRvLIPA5m" +
      "UVz+tI6KUTNBg+MdK/c++BBV0rlCc+nXFXA1b0sD0t9xgs3Vc0wfUy/ESOcqwNLXuPeZAgMBAAGj" +
      "MjAwMB0GA1UdDgQWBBRXXVKAZw0x2kBF3rkc/BjT4QcvmzAPBgNVHRMBAf8EBTADAQH/MA0GCSqG" +
      "SIb3DQEBCwUAA4GBAGbgcEjuLjmV9setSlpB/q7ShFXsi5dW4WMm4FHqU71uZoMrS+cRSHl31fc9" +
      "asoGhGItSk26xjUTuPDrZuxY8Xo40eIQfu+NKJFT6hhZVYN1fmEXEcSu0X911tva3Z9Pwk99DhYv" +
      "+H36FWdcurZyxv98W9FSCEDDbryL1fxD0v7F",
  );
  const spki =
    "MIGfMA0GCSqGSIb3DQEBAQUAA4GNADCBiQKBgQCqWrCmwR0vL3yA4w5MXij1Y6Cbf+kUbo0Gv6kY" +
    "Lp10KvAaHTcWOIqmluYcopy4/JdixK6MVMRAnchjadh+1Yna3CTsSYWlcUbyyDwOZlFc/rSOilEz" +
    "QYPjHSv3PvgQVdK5QnPp1xVwNW9LA9LfcYLN1XNMH1MvxEjnKsDS17j3mQIDAQAB";

  it("reads the public key from a certificate as SPKI DER", () => {
    const out = shisho.crypto.publicKeyFromCertificate(certificate);
    expect(Buffer.from(out).toString("base64")).toBe(spki);
    expect(() =>
      shisho.crypto.publicKeyFromCertificate(utf8("not a certificate")),
    ).toThrow(
      "shisho.crypto.publicKeyFromCertificate: not a DER X.509 certificate",
    );
  });

  it("refuses a certificate with trailing bytes, as Go does", () => {
    const trailing = bufferOf(
      Buffer.concat([Buffer.from(certificate), Buffer.from([0])]),
    );
    expect(() => shisho.crypto.publicKeyFromCertificate(trailing)).toThrow(
      "shisho.crypto.publicKeyFromCertificate: not a DER X.509 certificate (x509: trailing data)",
    );
  });

  it("says decodePKCS12 isn't supported in the mock", () => {
    expect(() =>
      shisho.crypto.decodePKCS12(new ArrayBuffer(4), "password"),
    ).toThrow(
      "shisho.crypto.decodePKCS12: not supported in the SDK mock; replace it with a stub that returns your fixture's keys",
    );
  });
});

describe("createMockShisho compress", () => {
  const sample = utf8("shisho compresses well. ".repeat(200));
  const pairs = [
    ["deflateRaw", "inflateRaw"],
    ["zlibCompress", "zlibDecompress"],
  ] as const;

  for (const [compress, decompress] of pairs) {
    for (const options of [
      undefined,
      { level: 0 },
      { level: 9 },
      { level: -1 },
    ]) {
      it(`round trips ${compress} with ${JSON.stringify(options)}`, () => {
        const packed = shisho.compress[compress](sample, options);
        expect(hex(shisho.compress[decompress](packed))).toBe(hex(sample));
      });
    }

    it(`limits ${decompress} output to maxOutputSize`, () => {
      const packed = shisho.compress[compress](sample);
      const size = sample.byteLength;
      expect(
        shisho.compress[decompress](packed, { maxOutputSize: size }).byteLength,
      ).toBe(size);
      expect(() =>
        shisho.compress[decompress](packed, { maxOutputSize: size - 1 }),
      ).toThrow(
        `shisho.compress.${decompress}: output is larger than maxOutputSize (${size - 1} bytes)`,
      );
    });
  }

  it("interoperates with zlib", () => {
    const raw = shisho.compress.deflateRaw(sample);
    expect(raw.byteLength).toBeLessThan(sample.byteLength);
    expect(hex(bufferOf(zlib.inflateRawSync(Buffer.from(raw))))).toBe(
      hex(sample),
    );
    const zl = shisho.compress.zlibCompress(sample);
    expect(hex(bufferOf(zlib.inflateSync(Buffer.from(zl))))).toBe(hex(sample));
    expect(
      hex(
        shisho.compress.inflateRaw(
          bufferOf(zlib.deflateRawSync(Buffer.from(sample), { level: 9 })),
        ),
      ),
    ).toBe(hex(sample));
    expect(
      hex(
        shisho.compress.zlibDecompress(
          bufferOf(zlib.deflateSync(Buffer.from(sample))),
        ),
      ),
    ).toBe(hex(sample));
  });

  describe("errors", () => {
    const junk = bufferOf(
      Buffer.concat([
        Buffer.from([0xff, 0xfe]),
        Buffer.from("not compressed data"),
      ]),
    );
    const c = shisho.compress;
    it.each([
      [
        "corrupt raw deflate",
        () => c.inflateRaw(junk),
        "shisho.compress.inflateRaw: ",
      ],
      [
        "corrupt zlib",
        () => c.zlibDecompress(junk),
        "shisho.compress.zlibDecompress: ",
      ],
      [
        "truncated zlib",
        () => c.zlibDecompress(c.zlibCompress(junk).slice(0, 4)),
        "shisho.compress.zlibDecompress: ",
      ],
      [
        "bad level",
        () => c.deflateRaw(junk, { level: 10 }),
        "shisho.compress.deflateRaw: level must be an integer from -1 to 9, got 10",
      ],
      [
        "zero limit",
        () => c.inflateRaw(junk, { maxOutputSize: 0 }),
        "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824",
      ],
      [
        "limit past the ceiling",
        () => c.inflateRaw(junk, { maxOutputSize: 1073741825 }),
        "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824",
      ],
      [
        "string limit",
        () => c.inflateRaw(junk, { maxOutputSize: "100" as never }),
        "shisho.compress.inflateRaw: maxOutputSize must be an integer from 1 to 1073741824",
      ],
      [
        "not a buffer",
        () => c.zlibCompress("text" as never),
        "shisho.compress.zlibCompress: data must be an ArrayBuffer",
      ],
    ])("%s", (_name, run, wantErr) => {
      expect(run).toThrow(wantErr);
    });
  });
});

describe("createMockShisho GCM nonces", () => {
  const key = repeat(7, 16);
  const data = utf8("hello");
  it("takes nonces up to 128 bytes, as Shisho does", () => {
    const nonce = repeat(1, 128);
    const sealed = shisho.crypto.aes.encrypt("gcm", key, nonce, data);
    expect(text(shisho.crypto.aes.decrypt("gcm", key, nonce, sealed))).toBe(
      "hello",
    );
  });
  it.each([
    [0, null],
    [129, repeat(1, 129)],
  ])("refuses a %i-byte nonce", (length, nonce) => {
    expect(() =>
      shisho.crypto.aes.encrypt("gcm", key, nonce as never, data),
    ).toThrow(
      `shisho.crypto.aes.encrypt: iv must be a nonce of 1 to 128 bytes for gcm (12 bytes is standard), got ${length}`,
    );
  });
});

describe("createMockShisho decompression errors", () => {
  it("reports the size limit before input that ends early, as Go does", () => {
    const whole = shisho.compress.zlibCompress(repeat(7, 200));
    const truncated = whole.slice(0, whole.byteLength - 1);
    expect(() =>
      shisho.compress.zlibDecompress(truncated, { maxOutputSize: 100 }),
    ).toThrow(
      "shisho.compress.zlibDecompress: output is larger than maxOutputSize (100 bytes)",
    );
  });

  it.each([
    ["empty raw deflate", () => shisho.compress.inflateRaw(new ArrayBuffer(0))],
    [
      "truncated zlib",
      () =>
        shisho.compress.zlibDecompress(
          shisho.compress.zlibCompress(utf8("hello hello hello")).slice(0, 4),
        ),
    ],
  ])("words %s as Go does", (_name, run) => {
    expect(run).toThrow(/: unexpected EOF$/);
  });
});

describe("createMockShisho http response errors", () => {
  it("prefixes a JSON parse failure as Shisho does", () => {
    const mock = createMockShisho({
      fetch: { "https://example.com/": { status: 200, body: "not json" } },
    });
    const response = mock.http.fetch("https://example.com/");
    expect(() => response.json()).toThrow(
      "shisho.http.fetch: response.json(): failed to parse JSON: ",
    );
  });
});

describe("createMockShisho thrown values", () => {
  // Shisho throws a host API's error as an Error whose message starts with
  // the API's name.
  it.each([
    ["crypto", () => shisho.crypto.hash("sha3" as never, utf8("abc"))],
    ["compress", () => shisho.compress.inflateRaw(new ArrayBuffer(0))],
    ["encoding", () => shisho.encoding.hexDecode("zz")],
    ["yaml", () => shisho.yaml.parse("a: [")],
    ["sleep", () => shisho.sleep(-1)],
    ["url.parse", () => shisho.url.parse("not a url")],
    ["url.decodeURIComponent", () => shisho.url.decodeURIComponent("%E0%A4%A")],
  ])("throws %s errors as Errors, as Shisho does", (_name, run) => {
    let thrown: unknown;
    try {
      run();
    } catch (err) {
      thrown = err;
    }
    expect(thrown).toBeInstanceOf(Error);
    expect((thrown as Error).message).toMatch(/^shisho\./);
  });

  it("accepts an ArrayBuffer from another realm and refuses a look-alike", () => {
    const foreign = runInNewContext("new Uint8Array([97, 98, 99]).buffer");
    expect(hex(shisho.crypto.hash("sha256", foreign))).toBe(
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    );
    const lookAlike = { [Symbol.toStringTag]: "ArrayBuffer", byteLength: 3 };
    expect(() => shisho.crypto.hash("sha256", lookAlike as never)).toThrow(
      "shisho.crypto.hash: data must be an ArrayBuffer",
    );
  });
});
