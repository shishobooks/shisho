// A test plugin for manual QA of the crypto, compress, and encoding host
// APIs. Every check logs one line starting with PASS, FAIL, or SKIP, and the
// returned title gives the totals, so a scan shows at a glance whether
// anything failed. Values that should be compared with openssl and shasum
// are logged in full.
var plugin = (function () {
  // shisho isn't defined until a hook runs, so parse() sets this.
  var enc;
  var results = { pass: 0, fail: 0, skip: 0 };

  function report(status, name, detail) {
    results[status.toLowerCase()]++;
    var line = "qa-crypto " + status + " " + name + (detail ? ": " + detail : "");
    if (status === "FAIL") {
      shisho.log.error(line);
    } else {
      shisho.log.info(line);
    }
  }

  function check(name, fn) {
    try {
      var detail = fn();
      report("PASS", name, detail);
    } catch (e) {
      report("FAIL", name, String(e));
    }
  }

  function expectEqual(actual, expected, what) {
    if (actual !== expected) {
      throw new Error(what + " is " + actual + ", expected " + expected);
    }
    return what + " = " + actual;
  }

  function expectThrows(fn, what) {
    try {
      fn();
    } catch (e) {
      return what + " threw: " + String(e);
    }
    throw new Error(what + " did not throw");
  }

  function hex(buffer) {
    return enc.hexEncode(buffer);
  }

  function bytes(text) {
    return enc.utf8Encode(text);
  }

  function assetsDir() {
    var dir = shisho.config.get("assetsDir");
    return dir ? dir.replace(/\/+$/, "") : "";
  }

  function withAsset(name, fn) {
    return function () {
      var dir = assetsDir();
      if (!dir) {
        report(
          "SKIP",
          name,
          "set Assets folder in the plugin's settings to {plugin_dir}/local/qa-crypto",
        );
        return;
      }
      check(name, function () {
        return fn(dir);
      });
    };
  }

  function runChecks() {
    var word = bytes("shisho");

    // 1. Hashes
    check("sha256", function () {
      return expectEqual(
        hex(shisho.crypto.hash("sha256", word)),
        "8d45cff74fc62049331ad36320cd87b2dff25022f0cd04c95adf3a5ac84411c6",
        "sha256(shisho)",
      );
    });
    check("md5", function () {
      return expectEqual(
        hex(shisho.crypto.hash("md5", word)),
        "bca167b96fae9c9f2f0a05fafe95e2e3",
        "md5(shisho)",
      );
    });

    // 2. HMAC
    check("hmac-sha256", function () {
      return expectEqual(
        hex(shisho.crypto.hmac("sha256", bytes("key"), word)),
        "e7bf112ae11f900a1ded468bf83aa9c65b36319d45b8dd17443940d8f9cd96b5",
        "hmac-sha256(key, shisho)",
      );
    });

    // 3. Cipher round trips
    check("aes-cbc round trip", function () {
      var key = shisho.crypto.randomBytes(32);
      var iv = shisho.crypto.randomBytes(16);
      var sealed = shisho.crypto.aes.encrypt("cbc", key, iv, word);
      return expectEqual(
        enc.utf8Decode(shisho.crypto.aes.decrypt("cbc", key, iv, sealed)),
        "shisho",
        "decrypted",
      );
    });
    check("aes-gcm round trip", function () {
      var key = shisho.crypto.randomBytes(16);
      var nonce = shisho.crypto.randomBytes(12);
      var aad = bytes("header");
      var sealed = shisho.crypto.aes.encrypt("gcm", key, nonce, word, {
        additionalData: aad,
      });
      return expectEqual(
        enc.utf8Decode(
          shisho.crypto.aes.decrypt("gcm", key, nonce, sealed, {
            additionalData: aad,
          }),
        ),
        "shisho",
        "decrypted",
      );
    });
    check("rc4 round trip", function () {
      var key = bytes("Secret");
      var sealed = shisho.crypto.rc4.encrypt(key, word);
      return expectEqual(
        enc.utf8Decode(shisho.crypto.rc4.decrypt(key, sealed)),
        "shisho",
        "decrypted",
      );
    });

    // 4. RSA signatures
    check("rsa sign and verify", function () {
      var pair = shisho.crypto.rsa.generateKey(2048);
      var message = bytes("shisho signs this");
      var sig = shisho.crypto.rsa.sign("pss", "sha256", pair.privateKey, message);
      var tampered = message.slice(0);
      new Uint8Array(tampered)[0] ^= 1;
      var good = shisho.crypto.rsa.verify("pss", "sha256", pair.publicKey, message, sig);
      var bad = shisho.crypto.rsa.verify("pss", "sha256", pair.publicKey, tampered, sig);
      if (!good || bad) {
        throw new Error("verify gave " + good + " for the message and " + bad + " for the changed one");
      }
      return "verifies the message, rejects it after one byte changes";
    });

    // 5. Certificate public key
    withAsset("public key from cert.der", function (dir) {
      var spki = shisho.crypto.publicKeyFromCertificate(
        shisho.fs.readFile(dir + "/cert.der"),
      );
      return (
        "compare with `openssl x509 -in cert.pem -noout -pubkey | grep -v -- ----- | tr -d '\\n'`: " +
        enc.base64Encode(spki)
      );
    })();

    // 6. PKCS#12 bundle
    withAsset("decode bundle.p12", function (dir) {
      var data = shisho.fs.readFile(dir + "/bundle.p12");
      var bundle = shisho.crypto.decodePKCS12(data, "qa");
      var cert = shisho.fs.readFile(dir + "/cert.der");
      if (hex(bundle.certificate) !== hex(cert)) {
        throw new Error("the bundle's certificate is not cert.der");
      }
      var message = bytes("signed with the bundle's key");
      var sig = shisho.crypto.rsa.sign("pkcs1v15", "sha256", bundle.privateKey, message);
      var spki = shisho.crypto.publicKeyFromCertificate(cert);
      if (!shisho.crypto.rsa.verify("pkcs1v15", "sha256", spki, message, sig)) {
        throw new Error("the bundle's key doesn't match its certificate");
      }
      return "opens with password qa; its certificate is cert.der and its key matches it";
    })();
    withAsset("bundle.p12 with a wrong password", function (dir) {
      var data = shisho.fs.readFile(dir + "/bundle.p12");
      return expectThrows(function () {
        shisho.crypto.decodePKCS12(data, "not-qa");
      }, "decodePKCS12 with password not-qa");
    })();

    // 7. Compression round trips
    check("deflate round trip", function () {
      var text = "shisho shisho shisho shisho shisho";
      var packed = shisho.compress.deflateRaw(bytes(text));
      return expectEqual(
        enc.utf8Decode(shisho.compress.inflateRaw(packed)),
        text,
        "inflated (" + packed.byteLength + " bytes deflated)",
      );
    });
    check("zlib round trip", function () {
      var text = "shisho shisho shisho shisho shisho";
      var packed = shisho.compress.zlibCompress(bytes(text));
      return expectEqual(
        enc.utf8Decode(shisho.compress.zlibDecompress(packed)),
        text,
        "decompressed",
      );
    });

    // 8. Encodings
    check("base64", function () {
      return expectEqual(enc.base64Encode(word), "c2hpc2hv", "base64(shisho)");
    });
    check("hex", function () {
      return expectEqual(hex(word), "73686973686f", "hex(shisho)");
    });

    // 9. A clear error for a wrong-length key
    check("aes with a wrong-length key", function () {
      return expectThrows(function () {
        shisho.crypto.aes.decrypt("cbc", bytes("short"), shisho.crypto.randomBytes(16), word);
      }, "decrypt with a 5-byte key");
    });
  }

  return {
    fileParser: {
      parse: function (context) {
        enc = shisho.encoding;
        results = { pass: 0, fail: 0, skip: 0 };
        shisho.log.info("qa-crypto checking " + context.filePath);
        runChecks();
        var summary =
          results.pass + " passed, " + results.fail + " failed, " + results.skip + " skipped";
        shisho.log.info("qa-crypto done: " + summary);
        return { title: "QA crypto: " + summary };
      },
    },
  };
})();
