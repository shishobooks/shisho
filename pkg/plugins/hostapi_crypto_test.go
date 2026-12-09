package plugins

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/dop251/goja"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pkcs12 "software.sslmate.com/src/go-pkcs12"
)

func TestCryptoHash_KnownAnswers(t *testing.T) {
	t.Parallel()
	tests := []struct {
		algorithm string
		want      string
	}{
		{"md5", "900150983cd24fb0d6963f7d28e17f72"},
		{"sha1", "a9993e364706816aba3e25717850c26c9cd0d89d"},
		{"sha256", "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"},
		{"sha512", "ddaf35a193617abacc417349ae20413112e6fa4e89a97ea20a9eeee64b55d39a2192992a274fc1a836ba3c23a3feebbd454d4423643ce80e2a9ac94fa54ca49f"},
		{"crc32", "352441c2"},
	}
	for _, tt := range tests {
		t.Run(tt.algorithm, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "data", []byte("abc"))
			assert.Equal(t, tt.want, runHex(t, vm, `shisho.crypto.hash("`+tt.algorithm+`", data)`))
		})
	}
}

func TestCrypto_DoesNotChangeInput(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	plain := []byte("sixteen byte msg")
	setBytes(t, vm, "data", append([]byte(nil), plain...))
	setBytes(t, vm, "key", bytes.Repeat([]byte{7}, 16))
	setBytes(t, vm, "iv", bytes.Repeat([]byte{1}, 16))
	_, err := vm.RunString(`shisho.crypto.hash("sha256", data);
		shisho.crypto.aes.encrypt("cbc", key, iv, data, { padding: false });
		shisho.crypto.aes.decrypt("cbc", key, iv, data, { padding: false });
		shisho.crypto.aes.encrypt("ecb", key, null, data, { padding: false });
		shisho.crypto.aes.decrypt("ecb", key, null, data, { padding: false });
		shisho.crypto.rc4.encrypt(key, data);
		shisho.crypto.pc1.encrypt(key, data);
		shisho.crypto.pc1.decrypt(key, data);`)
	require.NoError(t, err)
	assert.Equal(t, plain, runBytes(t, vm, `data`))
}

func TestCryptoHMAC_KnownAnswers(t *testing.T) {
	t.Parallel()
	// RFC 2202 and RFC 4231 test case 2.
	tests := []struct {
		algorithm string
		want      string
	}{
		{"md5", "750c783e6ab0b503eaa86e310a5db738"},
		{"sha1", "effcdf6ae5eb2fa2d27416d5f184df9c259a7c79"},
		{"sha256", "5bdcc146bf60754e6a042426089575c75a003f089d2739839dec58b964ec3843"},
		{"sha512", "164b7a7bfcf819e2e395fbe73b56e0a387bd64222e831fd610270cd7ea2505549758bf75c05a994a6d034f65f8f0e6fdcaeab1a34d4a6b4b636e070a38bce737"},
	}
	for _, tt := range tests {
		t.Run(tt.algorithm, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "key", []byte("Jefe"))
			setBytes(t, vm, "data", []byte("what do ya want for nothing?"))
			assert.Equal(t, tt.want, runHex(t, vm, `shisho.crypto.hmac("`+tt.algorithm+`", key, data)`))
		})
	}
}

func TestCryptoRandomBytes(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	first := runBytes(t, vm, `shisho.crypto.randomBytes(32)`)
	second := runBytes(t, vm, `shisho.crypto.randomBytes(32)`)
	assert.Len(t, first, 32)
	assert.Len(t, second, 32)
	assert.NotEqual(t, first, second)
	assert.Empty(t, runBytes(t, vm, `shisho.crypto.randomBytes(0)`))
}

func TestCryptoAES_KnownAnswers(t *testing.T) {
	t.Parallel()
	const nistKey = "2b7e151628aed2a6abf7158809cf4f3c"
	const nistBlock = "6bc1bee22e409f96e93d7e117393172a"
	tests := []struct {
		name       string
		mode       string
		key        string
		iv         string // empty means null
		plaintext  string
		aad        string
		padding    string // JS literal for options.padding, empty to omit
		ciphertext string
	}{
		// NIST SP 800-38A F.2.1, first block.
		{"cbc 128 no padding", "cbc", nistKey, "000102030405060708090a0b0c0d0e0f", nistBlock, "", "false", "7649abac8119b246cee98e9b12e9197d"},
		// NIST SP 800-38A F.1.1 and F.1.5, first block.
		{"ecb 128 no padding", "ecb", nistKey, "", nistBlock, "", "false", "3ad77bb40d7a3660a89ecaf32466ef97"},
		{"ecb 256 no padding", "ecb", "603deb1015ca71be2b73aef0857d77811f352c073b6108d72d9810a30914dff4", "", nistBlock, "", "false", "f3eed1bdb5d2a03c064b5a7e3db181f8"},
		// PKCS#7 padding, checked against `openssl enc`.
		{"cbc 128 padded", "cbc", nistKey, "000102030405060708090a0b0c0d0e0f", "616263", "", "", "f327e7290b9b923d29d949db2c9f75cc"},
		{"ecb 128 padded", "ecb", nistKey, "", "616263", "", "true", "0da7d34a2c0c32bd408e96dbd66f3ffe"},
		// The GCM spec, test cases 2 and 4; ciphertext is followed by the tag.
		{"gcm 128", "gcm", "00000000000000000000000000000000", "000000000000000000000000", "00000000000000000000000000000000", "", "", "0388dace60b6a392f328c2b971b2fe78ab6e47d42cec13bdf53a67b21257bddf"},
		{
			"gcm 128 with additional data", "gcm", "feffe9928665731c6d6a8f9467308308", "cafebabefacedbaddecaf888",
			"d9313225f88406e5a55909c5aff5269a86a7a9531534f7da2e4c303d8a318a721c3c0c95956809532fcf0e2449a6b525b16aedf5aa0de657ba637b39",
			"feedfacedeadbeeffeedfacedeadbeefabaddad2", "",
			"42831ec2217774244b7221b784d0d49ce3aa212f2c02a4e035c17e2329aca12e21d514b25466931c7d8f6a5aac84aa051ba30b396a0aac973d58e091" + "5bc94fbc3221a5db94fae95ae7121a47",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setHex(t, vm, "key", tt.key)
			setHex(t, vm, "plaintext", tt.plaintext)
			setHex(t, vm, "ciphertext", tt.ciphertext)
			iv := "null"
			if tt.iv != "" {
				setHex(t, vm, "iv", tt.iv)
				iv = "iv"
			}
			options := "{}"
			switch {
			case tt.aad != "":
				setHex(t, vm, "aad", tt.aad)
				options = "{ additionalData: aad }"
			case tt.padding != "":
				options = "{ padding: " + tt.padding + " }"
			}
			call := func(fn, data string) string {
				return fmt.Sprintf(`shisho.crypto.aes.%s("%s", key, %s, %s, %s)`, fn, tt.mode, iv, data, options)
			}
			assert.Equal(t, tt.ciphertext, runHex(t, vm, call("encrypt", "plaintext")))
			assert.Equal(t, tt.plaintext, runHex(t, vm, call("decrypt", "ciphertext")))
		})
	}
}

func TestCryptoAES_RoundTripsEveryModeAndKeySize(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"cbc", "ecb", "gcm"} {
		for _, keySize := range []int{16, 24, 32} {
			t.Run(fmt.Sprintf("%s %d", mode, keySize), func(t *testing.T) {
				t.Parallel()
				vm := newHostAPIVM(t)
				setBytes(t, vm, "key", bytes.Repeat([]byte{7}, keySize))
				setBytes(t, vm, "data", []byte("shisho round trip, not a block multiple"))
				iv := "null"
				switch mode {
				case "cbc":
					setBytes(t, vm, "iv", bytes.Repeat([]byte{1}, 16))
					iv = "iv"
				case "gcm":
					setBytes(t, vm, "iv", bytes.Repeat([]byte{1}, 12))
					iv = "iv"
				}
				out := runBytes(t, vm, `var enc = shisho.crypto.aes.encrypt("`+mode+`", key, `+iv+`, data);
				shisho.crypto.aes.decrypt("`+mode+`", key, `+iv+`, enc)`)
				assert.Equal(t, "shisho round trip, not a block multiple", string(out))
			})
		}
	}
}

func TestCryptoAES_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{"wrong key length", `shisho.crypto.aes.decrypt("cbc", shortKey, iv16, block)`, "key must be 16, 24, or 32 bytes, got 5"},
		{"wrong iv length", `shisho.crypto.aes.encrypt("cbc", key, shortKey, block)`, "iv must be 16 bytes for cbc, got 5"},
		{"missing iv", `shisho.crypto.aes.encrypt("cbc", key, null, block)`, "iv must be 16 bytes for cbc, got 0"},
		{"unknown mode", `shisho.crypto.aes.encrypt("ctr", key, iv16, block)`, `unknown mode "ctr"`},
		{"bad padding", `shisho.crypto.aes.decrypt("cbc", key, iv16, block)`, "bad padding"},
		{"padding length past a block", `shisho.crypto.aes.decrypt("ecb", key, null, shisho.crypto.aes.encrypt("ecb", key, null, pad17, { padding: false }))`, "bad padding"},
		{"padding bytes that disagree", `shisho.crypto.aes.decrypt("ecb", key, null, shisho.crypto.aes.encrypt("ecb", key, null, padMixed, { padding: false }))`, "bad padding"},
		{"not a block multiple without padding", `shisho.crypto.aes.encrypt("ecb", key, null, odd, { padding: false })`, "multiple of 16 bytes"},
		{"ciphertext not a block multiple", `shisho.crypto.aes.decrypt("ecb", key, null, odd)`, "multiple of 16 bytes"},
		{"failed gcm tag", `var enc = shisho.crypto.aes.encrypt("gcm", key, iv12, block);
			new Uint8Array(enc)[0] ^= 1;
			shisho.crypto.aes.decrypt("gcm", key, iv12, enc)`, "authentication failed"},
		{"gcm additional data mismatch", `var enc = shisho.crypto.aes.encrypt("gcm", key, iv12, block, { additionalData: odd });
			shisho.crypto.aes.decrypt("gcm", key, iv12, enc)`, "authentication failed"},
		{"data not an ArrayBuffer", `shisho.crypto.aes.encrypt("cbc", key, iv16, "text")`, "data must be an ArrayBuffer"},
		{"gcm without a nonce", `shisho.crypto.aes.encrypt("gcm", key, null, block)`, "iv must be a nonce of 1 to 128 bytes for gcm (12 bytes is standard), got 0"},
		{"gcm nonce too long", `shisho.crypto.aes.encrypt("gcm", key, new ArrayBuffer(129), block)`, "iv must be a nonce of 1 to 128 bytes for gcm (12 bytes is standard), got 129"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "key", bytes.Repeat([]byte{7}, 16))
			setBytes(t, vm, "shortKey", []byte("short"))
			setBytes(t, vm, "iv16", bytes.Repeat([]byte{1}, 16))
			setBytes(t, vm, "iv12", bytes.Repeat([]byte{1}, 12))
			// block decrypts under key and iv16 to sixteen zero bytes, and a
			// last byte of zero is never valid PKCS#7 padding.
			c, err := aes.NewCipher(bytes.Repeat([]byte{7}, 16))
			require.NoError(t, err)
			block := make([]byte, 16)
			cipher.NewCBCEncrypter(c, bytes.Repeat([]byte{1}, 16)).CryptBlocks(block, make([]byte, 16))
			setBytes(t, vm, "block", block)
			setBytes(t, vm, "odd", []byte("seven b"))
			setBytes(t, vm, "pad17", append(bytes.Repeat([]byte{'a'}, 15), 17))
			setBytes(t, vm, "padMixed", append(bytes.Repeat([]byte{'a'}, 13), 3, 2, 3))

			_, err = vm.RunString(tt.script)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
			assert.Contains(t, err.Error(), "shisho.crypto.aes.")
		})
	}
}

// GCM takes nonces up to 128 bytes, the most common crypto libraries
// accept, so the SDK mock can match it.
func TestCryptoAES_GCMLongestNonce(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	setBytes(t, vm, "key", bytes.Repeat([]byte{7}, 16))
	v, err := vm.RunString(`var nonce = new ArrayBuffer(128);
		var data = shisho.encoding.utf8Encode("hello");
		shisho.encoding.utf8Decode(shisho.crypto.aes.decrypt("gcm", key, nonce, shisho.crypto.aes.encrypt("gcm", key, nonce, data)))`)
	require.NoError(t, err)
	assert.Equal(t, "hello", v.String())
}

func TestCryptoAES_LargeCBCDecryptIsFast(t *testing.T) {
	t.Parallel()
	const size = 50 << 20
	key := bytes.Repeat([]byte{9}, 32)
	iv := bytes.Repeat([]byte{3}, 16)
	plain := make([]byte, size)
	_, err := rand.Read(plain)
	require.NoError(t, err)
	// Pad with a full block of 16s, as PKCS#7 does for a block-multiple input.
	padded := append(plain, bytes.Repeat([]byte{16}, 16)...)
	c, err := aes.NewCipher(key)
	require.NoError(t, err)
	enc := make([]byte, len(padded))
	cipher.NewCBCEncrypter(c, iv).CryptBlocks(enc, padded)

	vm := newHostAPIVM(t)
	setBytes(t, vm, "key", key)
	setBytes(t, vm, "iv", iv)
	setBytes(t, vm, "enc", enc)

	start := time.Now()
	out := runBytes(t, vm, `shisho.crypto.aes.decrypt("cbc", key, iv, enc)`)
	elapsed := time.Since(start)

	assert.True(t, bytes.Equal(plain, out), "decrypted data must match")
	// The input converter timeout is five minutes; this should take well
	// under a second, so ten leaves room for slow CI machines.
	assert.Less(t, elapsed, 10*time.Second)
}

func TestCryptoRC4(t *testing.T) {
	t.Parallel()
	// Known answers from the original RC4 test vectors.
	tests := []struct{ key, plaintext, ciphertext string }{
		{"Key", "Plaintext", "bbf316e8d940af0ad3"},
		{"Wiki", "pedia", "1021bf0420"},
		{"Secret", "Attack at dawn", "45a01f645fc35b383552544b9bf5"},
	}
	for _, tt := range tests {
		t.Run(tt.key, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "key", []byte(tt.key))
			setBytes(t, vm, "plaintext", []byte(tt.plaintext))
			setHex(t, vm, "ciphertext", tt.ciphertext)
			assert.Equal(t, tt.ciphertext, runHex(t, vm, `shisho.crypto.rc4.encrypt(key, plaintext)`))
			assert.Equal(t, tt.plaintext, string(runBytes(t, vm, `shisho.crypto.rc4.decrypt(key, ciphertext)`)))
		})
	}

	t.Run("empty key", func(t *testing.T) {
		t.Parallel()
		vm := newHostAPIVM(t)
		_, err := vm.RunString(`shisho.crypto.rc4.encrypt(new ArrayBuffer(0), new ArrayBuffer(4))`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "shisho.crypto.rc4.encrypt: key must be 1 to 256 bytes, got 0")
	})
}

// PC1 runs in Go, where the VM's interrupt can't reach, so a long call stops
// itself once its hook's time is up.
func TestCryptoPC1_StopsWithItsHook(t *testing.T) {
	t.Parallel()
	rt := newHostAPIRuntime(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rt.hookCtx = ctx
	setHex(t, rt.vm, "key", "00102030405060708090a0b0c0d0e0f0")
	setBytes(t, rt.vm, "data", make([]byte, 4<<20))

	_, err := rt.vm.RunString(`shisho.crypto.pc1.decrypt(key, data); "finished"`)
	var interrupted *goja.InterruptedError
	require.ErrorAs(t, err, &interrupted)
}

func TestCryptoPC1(t *testing.T) {
	t.Parallel()
	// Known answers from the reference implementation of the Pukall cipher.
	tests := []struct{ name, keyHex, plaintext, ciphertext string }{
		{"stepped key", "00102030405060708090a0b0c0d0e0f0", "The Gift of the Magi", "5b552890d76d2203ebd91f9a9c47a3060eda50bb"},
		{"ascii key", "30313233343536373839616263646566", "Attack at dawn", "df570cd585e86573b7176db90e71"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setHex(t, vm, "key", tt.keyHex)
			setBytes(t, vm, "plaintext", []byte(tt.plaintext))
			setHex(t, vm, "ciphertext", tt.ciphertext)
			assert.Equal(t, tt.ciphertext, runHex(t, vm, `shisho.crypto.pc1.encrypt(key, plaintext)`))
			assert.Equal(t, tt.plaintext, string(runBytes(t, vm, `shisho.crypto.pc1.decrypt(key, ciphertext)`)))
		})
	}

	t.Run("round trip", func(t *testing.T) {
		t.Parallel()
		vm := newHostAPIVM(t)
		data := make([]byte, 5000)
		for i := range data {
			data[i] = byte(i * 7)
		}
		setHex(t, vm, "key", "00102030405060708090a0b0c0d0e0f0")
		setBytes(t, vm, "data", data)
		assert.Equal(t, data, runBytes(t, vm, `shisho.crypto.pc1.decrypt(key, shisho.crypto.pc1.encrypt(key, data))`))
	})

	t.Run("key that isn't 16 bytes", func(t *testing.T) {
		t.Parallel()
		vm := newHostAPIVM(t)
		_, err := vm.RunString(`shisho.crypto.pc1.decrypt(new ArrayBuffer(8), new ArrayBuffer(1))`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "shisho.crypto.pc1.decrypt: key must be 16 bytes, got 8")
	})
}

func TestCryptoRSA_GenerateKeyRoundTrips(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	setBytes(t, vm, "message", []byte("shisho"))
	_, err := vm.RunString(`var pair = shisho.crypto.rsa.generateKey(2048);`)
	require.NoError(t, err)

	privDER := runBytes(t, vm, `pair.privateKey`)
	key, err := x509.ParsePKCS8PrivateKey(privDER)
	require.NoError(t, err, "private key must be PKCS#8 DER")
	rsaKey, ok := key.(*rsa.PrivateKey)
	require.True(t, ok)
	assert.Equal(t, 2048, rsaKey.N.BitLen())
	pub, err := x509.ParsePKIXPublicKey(runBytes(t, vm, `pair.publicKey`))
	require.NoError(t, err, "public key must be SPKI DER")
	assert.True(t, rsaKey.PublicKey.Equal(pub))

	for _, padding := range []string{"pkcs1v15", "oaep"} {
		out := runBytes(t, vm, `shisho.crypto.rsa.decrypt("`+padding+`", pair.privateKey,
			shisho.crypto.rsa.encrypt("`+padding+`", pair.publicKey, message))`)
		assert.Equal(t, "shisho", string(out), padding)
	}
	out := runBytes(t, vm, `var opts = { hash: "sha1", label: message };
		shisho.crypto.rsa.decrypt("oaep", pair.privateKey, shisho.crypto.rsa.encrypt("oaep", pair.publicKey, message, opts), opts)`)
	assert.Equal(t, "shisho", string(out), "OAEP with a hash and label")

	for _, padding := range []string{"pkcs1v15", "pss"} {
		for _, hash := range []string{"sha1", "sha256", "sha512"} {
			val, err := vm.RunString(`var sig = shisho.crypto.rsa.sign("` + padding + `", "` + hash + `", pair.privateKey, message);
				var tampered = message.slice(0); new Uint8Array(tampered)[0] ^= 1;
				[shisho.crypto.rsa.verify("` + padding + `", "` + hash + `", pair.publicKey, message, sig),
				 shisho.crypto.rsa.verify("` + padding + `", "` + hash + `", pair.publicKey, tampered, sig)]`)
			require.NoError(t, err)
			assert.Equal(t, []interface{}{true, false}, val.Export(), "%s %s", padding, hash)
		}
	}
}

func TestCryptoRSA_InteropWithGo(t *testing.T) {
	t.Parallel()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	vm := newHostAPIVM(t)
	setBytes(t, vm, "pkcs1Private", x509.MarshalPKCS1PrivateKey(key))
	setBytes(t, vm, "pkcs1Public", x509.MarshalPKCS1PublicKey(&key.PublicKey))
	setBytes(t, vm, "message", []byte("shisho"))

	// A PKCS#1 private key signs, and Go verifies it.
	sig := runBytes(t, vm, `shisho.crypto.rsa.sign("pss", "sha256", pkcs1Private, message)`)
	digest := sha256.Sum256([]byte("shisho"))
	require.NoError(t, rsa.VerifyPSS(&key.PublicKey, crypto.SHA256, digest[:], sig, nil))

	// Go signs, and a PKCS#1 public key verifies it, whatever the PSS salt length.
	goSig, err := rsa.SignPSS(rand.Reader, key, crypto.SHA256, digest[:], &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto})
	require.NoError(t, err)
	setBytes(t, vm, "goSig", goSig)
	val, err := vm.RunString(`shisho.crypto.rsa.verify("pss", "sha256", pkcs1Public, message, goSig)`)
	require.NoError(t, err)
	assert.Equal(t, true, val.Export())

	// Go encrypts with OAEP SHA-256 (the default), and JavaScript decrypts.
	enc, err := rsa.EncryptOAEP(sha256.New(), rand.Reader, &key.PublicKey, []byte("shisho"), nil)
	require.NoError(t, err)
	setBytes(t, vm, "enc", enc)
	assert.Equal(t, "shisho", string(runBytes(t, vm, `shisho.crypto.rsa.decrypt("oaep", pkcs1Private, enc)`)))

	// Java's OAEPWithSHA-256AndMGF1Padding hashes with SHA-256 but uses
	// SHA-1 for MGF1.
	enc, err = rsa.EncryptOAEPWithOptions(rand.Reader, &key.PublicKey, []byte("shisho"), &rsa.OAEPOptions{Hash: crypto.SHA256, MGFHash: crypto.SHA1})
	require.NoError(t, err)
	setBytes(t, vm, "enc", enc)
	assert.Equal(t, "shisho", string(runBytes(t, vm, `shisho.crypto.rsa.decrypt("oaep", pkcs1Private, enc, { mgfHash: "sha1" })`)))
	jsEnc := runBytes(t, vm, `shisho.crypto.rsa.encrypt("oaep", pkcs1Public, message, { mgfHash: "sha1" })`)
	plain, err := key.Decrypt(nil, jsEnc, &rsa.OAEPOptions{Hash: crypto.SHA256, MGFHash: crypto.SHA1})
	require.NoError(t, err)
	assert.Equal(t, "shisho", string(plain))

	// A private key works where a public key is expected.
	val, err = vm.RunString(`shisho.crypto.rsa.verify("pss", "sha256", pkcs1Private, message, goSig)`)
	require.NoError(t, err)
	assert.Equal(t, true, val.Export())
}

func TestCryptoRSA_Errors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{"malformed private key", `shisho.crypto.rsa.sign("pss", "sha256", junk, message)`, "shisho.crypto.rsa.sign: privateKey is not an RSA private key in PKCS#1 or PKCS#8 DER"},
		{"malformed public key", `shisho.crypto.rsa.encrypt("oaep", junk, message)`, "shisho.crypto.rsa.encrypt: publicKey is not an RSA key in SPKI, PKCS#1, or PKCS#8 DER"},
		{"unknown padding", `shisho.crypto.rsa.encrypt("none", pair.publicKey, message)`, `unknown padding "none"`},
		{"unknown hash", `shisho.crypto.rsa.sign("pss", "sha3", pair.privateKey, message)`, `unknown hash "sha3"`},
		{"decryption failure", `shisho.crypto.rsa.decrypt("oaep", pair.privateKey, junk)`, "shisho.crypto.rsa.decrypt: decryption failed"},
		{"too small", `shisho.crypto.rsa.generateKey(512)`, "bits must be from 1024 to 4096, got 512"},
		{"too large", `shisho.crypto.rsa.generateKey(8192)`, "bits must be from 1024 to 4096, got 8192"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "junk", []byte("not a key"))
			setBytes(t, vm, "message", []byte("shisho"))
			_, err := vm.RunString(`var pair = shisho.crypto.rsa.generateKey(1024);`)
			require.NoError(t, err)
			_, err = vm.RunString(tt.script)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

// newTestCertificate returns a self-signed certificate and its key.
func newTestCertificate(t *testing.T, commonName string) (*x509.Certificate, *rsa.PrivateKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: commonName},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	cert, err := x509.ParseCertificate(der)
	require.NoError(t, err)
	return cert, key
}

func TestCryptoPublicKeyFromCertificate(t *testing.T) {
	t.Parallel()
	cert, key := newTestCertificate(t, "shisho")
	vm := newHostAPIVM(t)
	setBytes(t, vm, "cert", cert.Raw)
	setBytes(t, vm, "junk", []byte("not a certificate"))

	spki := runBytes(t, vm, `shisho.crypto.publicKeyFromCertificate(cert)`)
	want, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	require.NoError(t, err)
	assert.Equal(t, want, spki)

	_, err = vm.RunString(`shisho.crypto.publicKeyFromCertificate(junk)`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shisho.crypto.publicKeyFromCertificate: not a DER X.509 certificate")
}

func TestCryptoDecodePKCS12_FindsTheKeysCertificate(t *testing.T) {
	t.Parallel()
	leaf, key := newTestCertificate(t, "leaf")
	ca, _ := newTestCertificate(t, "ca")
	// The leaf comes second, so the bundle's first certificate isn't the key's.
	bundle, err := pkcs12.Modern2023.Encode(key, ca, []*x509.Certificate{leaf}, "qa")
	require.NoError(t, err)
	vm := newHostAPIVM(t)
	setBytes(t, vm, "bundle", bundle)
	_, err = vm.RunString(`var decoded = shisho.crypto.decodePKCS12(bundle, "qa");`)
	require.NoError(t, err)
	assert.Equal(t, leaf.Raw, runBytes(t, vm, `decoded.certificate`))
	val, err := vm.RunString(`decoded.caCertificates.length`)
	require.NoError(t, err)
	assert.Equal(t, int64(1), val.Export())
	assert.Equal(t, ca.Raw, runBytes(t, vm, `decoded.caCertificates[0]`))

	other, err := pkcs12.Modern2023.Encode(key, ca, nil, "qa")
	require.NoError(t, err)
	setBytes(t, vm, "other", other)
	_, err = vm.RunString(`shisho.crypto.decodePKCS12(other, "qa")`)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: no certificate in the bundle matches its private key")
}

func TestCryptoDecodePKCS12(t *testing.T) {
	t.Parallel()
	cert, key := newTestCertificate(t, "leaf")
	ca, _ := newTestCertificate(t, "ca")
	encoders := map[string]*pkcs12.Encoder{
		"modern (AES, SHA-256 MAC)": pkcs12.Modern2023,
		"legacy (3DES, SHA-1 MAC)":  pkcs12.LegacyDES,
	}
	for name, encoder := range encoders {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bundle, err := encoder.Encode(key, cert, []*x509.Certificate{ca}, "qa")
			require.NoError(t, err)
			vm := newHostAPIVM(t)
			setBytes(t, vm, "bundle", bundle)

			_, err = vm.RunString(`var decoded = shisho.crypto.decodePKCS12(bundle, "qa");`)
			require.NoError(t, err)
			privDER := runBytes(t, vm, `decoded.privateKey`)
			parsed, err := x509.ParsePKCS8PrivateKey(privDER)
			require.NoError(t, err, "private key must be PKCS#8 DER")
			assert.True(t, key.Equal(parsed))
			assert.Equal(t, cert.Raw, runBytes(t, vm, `decoded.certificate`))
			val, err := vm.RunString(`decoded.caCertificates.length`)
			require.NoError(t, err)
			assert.Equal(t, int64(1), val.Export())
			assert.Equal(t, ca.Raw, runBytes(t, vm, `decoded.caCertificates[0]`))

			_, err = vm.RunString(`shisho.crypto.decodePKCS12(bundle, "wrong")`)
			require.Error(t, err)
			assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: wrong password")
		})
	}

	t.Run("malformed bundle", func(t *testing.T) {
		t.Parallel()
		vm := newHostAPIVM(t)
		setBytes(t, vm, "junk", []byte("not a bundle"))
		_, err := vm.RunString(`shisho.crypto.decodePKCS12(junk, "qa")`)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "shisho.crypto.decodePKCS12: not a PKCS#12 bundle")
	})
}

func TestCrypto_RejectsNonBuffersWithoutReadingThem(t *testing.T) {
	t.Parallel()
	vm := newHostAPIVM(t)
	// Exporting either of these would run the getter or allocate a slice
	// for every index of the sparse array.
	val, err := vm.RunString(`var touched = false;
		var withGetter = {};
		Object.defineProperty(withGetter, "x", { enumerable: true, get: function () { touched = true; return 1; } });
		var sparse = []; sparse.length = 4294967295;
		var errors = [];
		[withGetter, sparse].forEach(function (arg) {
			try { shisho.crypto.hash("sha256", arg); } catch (e) { errors.push(String(e)); }
		});
		[touched, errors.length]`)
	require.NoError(t, err)
	assert.Equal(t, []interface{}{false, int64(2)}, val.Export())
}

func TestCrypto_ArgumentErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		script  string
		wantErr string
	}{
		{"unknown hash", `shisho.crypto.hash("sha3", data)`, `shisho.crypto.hash: unknown algorithm "sha3"`},
		{"hash of a string", `shisho.crypto.hash("sha256", "text")`, "shisho.crypto.hash: data must be an ArrayBuffer"},
		{"hmac with crc32", `shisho.crypto.hmac("crc32", data, data)`, `shisho.crypto.hmac: unknown algorithm "crc32"`},
		{"hmac key not a buffer", `shisho.crypto.hmac("sha256", "key", data)`, "shisho.crypto.hmac: key must be an ArrayBuffer"},
		{"negative random length", `shisho.crypto.randomBytes(-1)`, "shisho.crypto.randomBytes: length must be an integer from 0 to 65536"},
		{"fractional random length", `shisho.crypto.randomBytes(1.5)`, "shisho.crypto.randomBytes: length must be an integer from 0 to 65536"},
		{"huge random length", `shisho.crypto.randomBytes(65537)`, "shisho.crypto.randomBytes: length must be an integer from 0 to 65536"},
		{"null random length", `shisho.crypto.randomBytes(null)`, "shisho.crypto.randomBytes: length must be an integer from 0 to 65536"},
		{"string random length", `shisho.crypto.randomBytes("8")`, "shisho.crypto.randomBytes: length must be an integer from 0 to 65536"},
		{"string key bits", `shisho.crypto.rsa.generateKey("2048")`, "shisho.crypto.rsa.generateKey: bits must be from 1024 to 4096"},
		{"typed array", `shisho.crypto.hash("sha256", new Uint8Array(3))`, "shisho.crypto.hash: data must be an ArrayBuffer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			vm := newHostAPIVM(t)
			setBytes(t, vm, "data", []byte("abc"))
			_, err := vm.RunString(tt.script)
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

// TestQACryptoPlugin runs the manual QA plugin so it can't drift from the
// host APIs it exercises.
func TestQACryptoPlugin(t *testing.T) {
	t.Parallel()
	mgr, rt := setupHooksTestManager(t, "qa-crypto", "qa-crypto")
	ctx := context.Background()

	cert, key := newTestCertificate(t, "qa")
	bundle, err := pkcs12.Modern2023.Encode(key, cert, nil, "qa")
	require.NoError(t, err)
	assets := filepath.Join(mgr.pluginDir, "test", "qa-crypto")
	require.NoError(t, os.WriteFile(filepath.Join(assets, "cert.der"), cert.Raw, 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(assets, "bundle.p12"), bundle, 0o600))

	md, err := mgr.RunFileParser(ctx, rt, "/library/check.qacrypto", "qacrypto")
	require.NoError(t, err)
	assert.Equal(t, "QA crypto: 12 passed, 0 failed, 3 skipped", md.Title, "checks needing the assets folder skip until it's set")

	require.NoError(t, mgr.service.SetConfig(ctx, "test", "qa-crypto", "assetsDir", assets))
	md, err = mgr.RunFileParser(ctx, rt, "/library/check.qacrypto", "qacrypto")
	require.NoError(t, err)
	assert.Equal(t, "QA crypto: 15 passed, 0 failed, 0 skipped", md.Title)
}
