package plugins

import (
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	_ "crypto/md5" // Registers crypto.MD5, which crypto.Hash.New needs.
	"crypto/rand"
	"crypto/rc4" //nolint:gosec // Plugins need RC4 to read legacy formats that still use it.
	"crypto/rsa"
	_ "crypto/sha1"   //nolint:gosec // Registers crypto.SHA1 for formats and providers that still use it.
	_ "crypto/sha256" // Registers crypto.SHA256.
	_ "crypto/sha512" // Registers crypto.SHA512.
	"crypto/x509"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"unicode/utf8"

	"github.com/dop251/goja"
)

const (
	maxRandomBytes = 65536
	minRSABits     = 1024
	// maxRSABits keeps generateKey well inside the hook timeout: key
	// generation can't be interrupted, and 8192-bit keys can take minutes.
	maxRSABits = 4096
	// maxGCMNonceSize is the longest GCM nonce OpenSSL, and so Node, accepts.
	// Go has no limit, but a plugin can't test a longer one with the SDK mock.
	maxGCMNonceSize = 128
)

// digests are the hashes HMAC and RSA accept. crc32 is only for hash().
var digests = map[string]crypto.Hash{
	"md5":    crypto.MD5,
	"sha1":   crypto.SHA1,
	"sha256": crypto.SHA256,
	"sha512": crypto.SHA512,
}

// injectCryptoNamespace sets up shisho.crypto with hashes, HMAC, secure
// random bytes, AES, RC4, PC1, RSA, X.509 public keys, and PKCS#12 bundles.
// Plugins would otherwise bundle pure-JavaScript versions, which Goja runs
// too slowly for large inputs and whose random numbers aren't safe for keys.
func injectCryptoNamespace(vm *goja.Runtime, shishoObj *goja.Object, rt *Runtime) error {
	cryptoObj := vm.NewObject()
	if err := shishoObj.Set("crypto", cryptoObj); err != nil {
		return fmt.Errorf("failed to set shisho.crypto: %w", err)
	}

	cryptoObj.Set("hash", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.hash"
		algorithm := call.Argument(0).String()
		data := bytesArg(vm, call, 1, api, "data")
		var h hash.Hash
		switch d, ok := digests[algorithm]; {
		case algorithm == "crc32":
			h = crc32.NewIEEE()
		case ok:
			h = d.New()
		default:
			throwf(vm, api, "unknown algorithm %q (use md5, sha1, sha256, sha512, or crc32)", algorithm)
		}
		h.Write(data)
		return vm.ToValue(vm.NewArrayBuffer(h.Sum(nil)))
	})

	cryptoObj.Set("hmac", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.hmac"
		algorithm := call.Argument(0).String()
		d, ok := digests[algorithm]
		if !ok {
			throwf(vm, api, "unknown algorithm %q (use md5, sha1, sha256, or sha512)", algorithm)
		}
		key := bytesArg(vm, call, 1, api, "key")
		data := bytesArg(vm, call, 2, api, "data")
		mac := hmac.New(d.New, key)
		mac.Write(data)
		return vm.ToValue(vm.NewArrayBuffer(mac.Sum(nil)))
	})

	cryptoObj.Set("randomBytes", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.randomBytes"
		n, ok := intValue(call.Argument(0), 0, maxRandomBytes)
		if !ok {
			throwf(vm, api, "length must be an integer from 0 to %d, got %s", maxRandomBytes, call.Argument(0).String())
		}
		buf := make([]byte, n)
		if _, err := rand.Read(buf); err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(vm.NewArrayBuffer(buf))
	})

	cryptoObj.Set("publicKeyFromCertificate", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.publicKeyFromCertificate"
		der := bytesArg(vm, call, 0, api, "certificate")
		cert, err := x509.ParseCertificate(der)
		if err != nil {
			throwf(vm, api, "not a DER X.509 certificate (%v)", err)
		}
		// Copy: RawSubjectPublicKeyInfo points into der, the plugin's buffer.
		return vm.ToValue(vm.NewArrayBuffer(append([]byte(nil), cert.RawSubjectPublicKeyInfo...)))
	})

	cryptoObj.Set("decodePKCS12", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.decodePKCS12"
		data := bytesArg(vm, call, 0, api, "data")
		if len(data) > maxPKCS12Size {
			throwf(vm, api, "data is larger than %d MiB", maxPKCS12Size>>20)
		}
		password := ""
		if !isAbsent(call.Argument(1)) {
			// Check the length in UTF-16 units before converting, so a huge
			// string is refused without copying it. A character takes at
			// most two.
			str := call.Argument(1).ToString()
			if s, ok := str.(goja.String); ok && s.Length() > 2*maxPKCS12PasswordLength {
				throwf(vm, api, "password is longer than %d characters", maxPKCS12PasswordLength)
			}
			password = str.String()
		}
		if utf8.RuneCountInString(password) > maxPKCS12PasswordLength {
			throwf(vm, api, "password is longer than %d characters", maxPKCS12PasswordLength)
		}
		ctx := rt.hookCtx
		inHook := ctx != nil
		if !inHook {
			var cancel context.CancelFunc
			ctx, cancel = context.WithTimeout(context.Background(), pkcs12DecodeTimeout)
			defer cancel()
		}
		decoded, err := decodePKCS12InHelper(ctx, data, password, LogData(rt.scope, rt.pluginID))
		if errors.Is(err, errPKCS12Deadline) {
			if inHook {
				rt.vm.Interrupt(ctx.Err())
				return goja.Undefined()
			}
			throwf(vm, api, "decoding took longer than %v", pkcs12DecodeTimeout)
		}
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		if decoded.Error != "" {
			throwf(vm, api, "%s", decoded.Error)
		}
		cas := make([]any, len(decoded.CACertificates))
		for i, ca := range decoded.CACertificates {
			cas[i] = vm.NewArrayBuffer(ca)
		}
		result := vm.NewObject()
		result.Set("privateKey", vm.NewArrayBuffer(decoded.PrivateKey))   //nolint:errcheck
		result.Set("certificate", vm.NewArrayBuffer(decoded.Certificate)) //nolint:errcheck
		result.Set("caCertificates", vm.NewArray(cas...))                 //nolint:errcheck
		return result
	})

	aesObj := vm.NewObject()
	aesObj.Set("encrypt", aesFunc(vm, "shisho.crypto.aes.encrypt", true))  //nolint:errcheck
	aesObj.Set("decrypt", aesFunc(vm, "shisho.crypto.aes.decrypt", false)) //nolint:errcheck
	if err := cryptoObj.Set("aes", aesObj); err != nil {
		return fmt.Errorf("failed to set shisho.crypto.aes: %w", err)
	}

	rc4Obj := vm.NewObject()
	rc4Obj.Set("encrypt", rc4Func(vm, "shisho.crypto.rc4.encrypt")) //nolint:errcheck
	rc4Obj.Set("decrypt", rc4Func(vm, "shisho.crypto.rc4.decrypt")) //nolint:errcheck
	if err := cryptoObj.Set("rc4", rc4Obj); err != nil {
		return fmt.Errorf("failed to set shisho.crypto.rc4: %w", err)
	}

	pc1Obj := vm.NewObject()
	pc1Obj.Set("encrypt", pc1Func(rt, "shisho.crypto.pc1.encrypt", false)) //nolint:errcheck
	pc1Obj.Set("decrypt", pc1Func(rt, "shisho.crypto.pc1.decrypt", true))  //nolint:errcheck
	if err := cryptoObj.Set("pc1", pc1Obj); err != nil {
		return fmt.Errorf("failed to set shisho.crypto.pc1: %w", err)
	}

	rsaObj := vm.NewObject()
	injectRSAFunctions(vm, rsaObj)
	if err := cryptoObj.Set("rsa", rsaObj); err != nil {
		return fmt.Errorf("failed to set shisho.crypto.rsa: %w", err)
	}

	return nil
}

// certificateForKey picks the certificate whose public key belongs to key and
// returns it with the rest in their order. The decoder takes the bundle's
// first certificate as the key's, but nothing requires bundles to list it
// first.
func certificateForKey(key any, certs []*x509.Certificate) (*x509.Certificate, []*x509.Certificate, bool) {
	signer, ok := key.(crypto.Signer)
	if !ok {
		return nil, nil, false
	}
	for i, cert := range certs {
		pub, ok := cert.PublicKey.(interface{ Equal(x crypto.PublicKey) bool })
		if ok && pub.Equal(signer.Public()) {
			others := append(append([]*x509.Certificate(nil), certs[:i]...), certs[i+1:]...)
			return cert, others, true
		}
	}
	return nil, nil, false
}

// aesFunc returns shisho.crypto.aes.encrypt or decrypt, which take
// (mode, key, iv, data, options).
func aesFunc(vm *goja.Runtime, api string, encrypt bool) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		mode := call.Argument(0).String()
		key := bytesArg(vm, call, 1, api, "key")
		iv := optionalBytesArg(vm, call.Argument(2), api, "iv")
		data := bytesArg(vm, call, 3, api, "data")

		block, err := aes.NewCipher(key)
		if err != nil {
			throwf(vm, api, "key must be 16, 24, or 32 bytes, got %d", len(key))
		}

		var out []byte
		switch mode {
		case "cbc", "ecb":
			if mode == "cbc" && len(iv) != aes.BlockSize {
				throwf(vm, api, "iv must be 16 bytes for cbc, got %d", len(iv))
			}
			padding := true
			if val := option(vm, call, 4, "padding"); val != nil {
				padding = val.ToBoolean()
			}
			out = aesBlockMode(vm, api, block, mode, iv, data, padding, encrypt)
		case "gcm":
			if len(iv) == 0 || len(iv) > maxGCMNonceSize {
				throwf(vm, api, "iv must be a nonce of 1 to %d bytes for gcm (12 bytes is standard), got %d", maxGCMNonceSize, len(iv))
			}
			var additionalData []byte
			if val := option(vm, call, 4, "additionalData"); val != nil {
				additionalData = optionalBytesArg(vm, val, api, "additionalData")
			}
			out = aesGCM(vm, api, block, iv, data, additionalData, encrypt)
		default:
			throwf(vm, api, "unknown mode %q (use cbc, ecb, or gcm)", mode)
		}
		return vm.ToValue(vm.NewArrayBuffer(out))
	}
}

// aesBlockMode runs CBC or ECB, adding or removing PKCS#7 padding when
// padding is on. It never writes to data, which is the plugin's buffer.
func aesBlockMode(vm *goja.Runtime, api string, block cipher.Block, mode string, iv, data []byte, padding, encrypt bool) []byte {
	in := data
	if encrypt && padding {
		n := aes.BlockSize - len(data)%aes.BlockSize
		in = make([]byte, len(data)+n)
		copy(in, data)
		for i := len(data); i < len(in); i++ {
			in[i] = byte(n)
		}
	}
	if len(in)%aes.BlockSize != 0 {
		if encrypt {
			throwf(vm, api, "data must be a multiple of 16 bytes when padding is off, got %d", len(in))
		}
		throwf(vm, api, "data must be a multiple of 16 bytes, got %d", len(in))
	}

	out := make([]byte, len(in))
	switch {
	case mode == "cbc" && encrypt:
		cipher.NewCBCEncrypter(block, iv).CryptBlocks(out, in)
	case mode == "cbc":
		cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, in)
	default:
		for i := 0; i < len(in); i += aes.BlockSize {
			if encrypt {
				block.Encrypt(out[i:], in[i:])
			} else {
				block.Decrypt(out[i:], in[i:])
			}
		}
	}

	if encrypt || !padding {
		return out
	}
	if len(out) == 0 {
		throwf(vm, api, "data must be a multiple of 16 bytes, got 0")
	}
	n := int(out[len(out)-1])
	if n == 0 || n > aes.BlockSize {
		throwf(vm, api, "bad padding (wrong key or iv, or the data isn't padded)")
	}
	for _, b := range out[len(out)-n:] {
		if int(b) != n {
			throwf(vm, api, "bad padding (wrong key or iv, or the data isn't padded)")
		}
	}
	return out[:len(out)-n]
}

// aesGCM encrypts to ciphertext followed by the tag, or decrypts that layout.
func aesGCM(vm *goja.Runtime, api string, block cipher.Block, nonce, data, additionalData []byte, encrypt bool) []byte {
	gcm, err := cipher.NewGCMWithNonceSize(block, len(nonce))
	if err != nil {
		throwf(vm, api, "%v", err)
	}
	if encrypt {
		return gcm.Seal(nil, nonce, data, additionalData)
	}
	out, err := gcm.Open(nil, nonce, data, additionalData)
	if err != nil {
		throwf(vm, api, "authentication failed (wrong key, nonce, or additional data, or the data was changed)")
	}
	return out
}

// rc4Func returns shisho.crypto.rc4.encrypt or decrypt, which are the same
// operation.
func rc4Func(vm *goja.Runtime, api string) func(goja.FunctionCall) goja.Value {
	return func(call goja.FunctionCall) goja.Value {
		key := bytesArg(vm, call, 0, api, "key")
		data := bytesArg(vm, call, 1, api, "data")
		c, err := rc4.NewCipher(key) //nolint:gosec // See the import.
		if err != nil {
			throwf(vm, api, "key must be 1 to 256 bytes, got %d", len(key))
		}
		out := make([]byte, len(data))
		c.XORKeyStream(out, data)
		return vm.ToValue(vm.NewArrayBuffer(out))
	}
}

// pc1Func returns shisho.crypto.pc1.encrypt or decrypt, which take
// (key, data). Plugins need PC1 to read legacy formats that still use it.
func pc1Func(rt *Runtime, api string, decrypt bool) func(goja.FunctionCall) goja.Value {
	vm := rt.vm
	return func(call goja.FunctionCall) goja.Value {
		key := bytesArg(vm, call, 0, api, "key")
		data := bytesArg(vm, call, 1, api, "data")
		if len(key) != pc1KeySize {
			throwf(vm, api, "key must be %d bytes, got %d", pc1KeySize, len(key))
		}
		// The VM's interrupt can't reach this Go loop, so a call over a
		// whole book stops itself when its hook's time is up.
		ctx := rt.hookCtx
		if ctx == nil {
			ctx = context.Background()
		}
		out, err := pc1(ctx, key, data, decrypt)
		if err != nil {
			rt.vm.Interrupt(err)
			return goja.Undefined()
		}
		return vm.ToValue(vm.NewArrayBuffer(out))
	}
}

// pc1CheckEvery is how many bytes PC1 runs between checks for the end of
// its hook, about 20 milliseconds of work.
const pc1CheckEvery = 1 << 20

// pc1KeySize is the size of a PC1 key: 128 bits.
const pc1KeySize = 16

// pc1 runs the PC1 (Pukall) stream cipher with a 128-bit key over data and
// returns the result, or ctx's error once ctx ends. Its keystream depends on
// the plaintext, so encrypting and decrypting differ.
func pc1(ctx context.Context, key, data []byte, decrypt bool) ([]byte, error) {
	var w [8]uint16
	for i := range w {
		w[i] = uint16(key[2*i])<<8 | uint16(key[2*i+1])
	}
	out := make([]byte, len(data))
	var sum1, sum2 uint16
	for i, c := range data {
		if i%pc1CheckEvery == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
		}
		var t, x uint16
		for j := uint16(0); j < uint16(len(w)); j++ {
			t ^= w[j]
			sum2 = (sum2+j)*20021 + sum1
			sum1 = t * 346
			sum2 += sum1
			t = t*20021 + 1
			x ^= t ^ sum2
		}
		p := c ^ byte(x>>8) ^ byte(x)
		plain := c
		if decrypt {
			plain = p
		}
		k := uint16(plain) * 257
		for j := range w {
			w[j] ^= k
		}
		out[i] = p
	}
	return out, nil
}

// injectRSAFunctions sets up shisho.crypto.rsa.
func injectRSAFunctions(vm *goja.Runtime, rsaObj *goja.Object) {
	rsaObj.Set("generateKey", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.rsa.generateKey"
		bits, ok := intValue(call.Argument(0), minRSABits, maxRSABits)
		if !ok {
			throwf(vm, api, "bits must be from %d to %d, got %s", minRSABits, maxRSABits, call.Argument(0).String())
		}
		key, err := rsa.GenerateKey(rand.Reader, bits)
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		privateDER, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		publicDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		result := vm.NewObject()
		result.Set("privateKey", vm.NewArrayBuffer(privateDER)) //nolint:errcheck
		result.Set("publicKey", vm.NewArrayBuffer(publicDER))   //nolint:errcheck
		return result
	})

	rsaObj.Set("encrypt", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.rsa.encrypt"
		padding := call.Argument(0).String()
		key := rsaPublicKey(vm, api, bytesArg(vm, call, 1, api, "publicKey"))
		data := bytesArg(vm, call, 2, api, "data")
		var out []byte
		var err error
		switch padding {
		case "pkcs1v15":
			out, err = rsa.EncryptPKCS1v15(rand.Reader, key, data) //nolint:staticcheck // Plugins need it for formats and providers that still use it.
		case "oaep":
			out, err = rsa.EncryptOAEPWithOptions(rand.Reader, key, data, oaepOptions(vm, call, api))
		default:
			throwf(vm, api, "unknown padding %q (use pkcs1v15 or oaep)", padding)
		}
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(vm.NewArrayBuffer(out))
	})

	rsaObj.Set("decrypt", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.rsa.decrypt"
		padding := call.Argument(0).String()
		key := rsaPrivateKey(vm, api, bytesArg(vm, call, 1, api, "privateKey"))
		data := bytesArg(vm, call, 2, api, "data")
		var out []byte
		var err error
		switch padding {
		case "pkcs1v15":
			out, err = rsa.DecryptPKCS1v15(nil, key, data) //nolint:staticcheck // Plugins need it for formats and providers that still use it.
		case "oaep":
			out, err = key.Decrypt(nil, data, oaepOptions(vm, call, api))
		default:
			throwf(vm, api, "unknown padding %q (use pkcs1v15 or oaep)", padding)
		}
		if err != nil {
			throwf(vm, api, "decryption failed (wrong key or padding, or the data was changed)")
		}
		return vm.ToValue(vm.NewArrayBuffer(out))
	})

	rsaObj.Set("sign", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.rsa.sign"
		padding := call.Argument(0).String()
		h := rsaDigest(vm, api, call.Argument(1).String())
		key := rsaPrivateKey(vm, api, bytesArg(vm, call, 2, api, "privateKey"))
		digest := digestOf(h, bytesArg(vm, call, 3, api, "data"))
		var sig []byte
		var err error
		switch padding {
		case "pkcs1v15":
			sig, err = rsa.SignPKCS1v15(nil, key, h, digest)
		case "pss":
			sig, err = rsa.SignPSS(rand.Reader, key, h, digest, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthEqualsHash})
		default:
			throwf(vm, api, "unknown padding %q (use pkcs1v15 or pss)", padding)
		}
		if err != nil {
			throwf(vm, api, "%v", err)
		}
		return vm.ToValue(vm.NewArrayBuffer(sig))
	})

	rsaObj.Set("verify", func(call goja.FunctionCall) goja.Value { //nolint:errcheck
		const api = "shisho.crypto.rsa.verify"
		padding := call.Argument(0).String()
		h := rsaDigest(vm, api, call.Argument(1).String())
		key := rsaPublicKey(vm, api, bytesArg(vm, call, 2, api, "publicKey"))
		digest := digestOf(h, bytesArg(vm, call, 3, api, "data"))
		sig := bytesArg(vm, call, 4, api, "signature")
		var err error
		switch padding {
		case "pkcs1v15":
			err = rsa.VerifyPKCS1v15(key, h, digest, sig)
		case "pss":
			err = rsa.VerifyPSS(key, h, digest, sig, &rsa.PSSOptions{SaltLength: rsa.PSSSaltLengthAuto})
		default:
			throwf(vm, api, "unknown padding %q (use pkcs1v15 or pss)", padding)
		}
		return vm.ToValue(err == nil)
	})
}

// rsaDigest returns the named hash for RSA signing and OAEP.
func rsaDigest(vm *goja.Runtime, api, name string) crypto.Hash {
	h, ok := digests[name]
	if !ok {
		throwf(vm, api, "unknown hash %q (use md5, sha1, sha256, or sha512)", name)
	}
	return h
}

func digestOf(h crypto.Hash, data []byte) []byte {
	hasher := h.New()
	hasher.Write(data)
	return hasher.Sum(nil)
}

// oaepOptions reads the hash (default SHA-256), the MGF1 hash (default the
// same as the hash), and the label from the options in argument 3.
func oaepOptions(vm *goja.Runtime, call goja.FunctionCall, api string) *rsa.OAEPOptions {
	opts := &rsa.OAEPOptions{Hash: crypto.SHA256}
	if val := option(vm, call, 3, "hash"); val != nil {
		opts.Hash = rsaDigest(vm, api, val.String())
	}
	opts.MGFHash = opts.Hash
	if val := option(vm, call, 3, "mgfHash"); val != nil {
		opts.MGFHash = rsaDigest(vm, api, val.String())
	}
	if val := option(vm, call, 3, "label"); val != nil {
		opts.Label = optionalBytesArg(vm, val, api, "label")
	}
	return opts
}

// rsaPrivateKey parses a PKCS#1 or PKCS#8 DER RSA private key.
func rsaPrivateKey(vm *goja.Runtime, api string, der []byte) *rsa.PrivateKey {
	key, ok := parseRSAPrivateKey(der)
	if !ok {
		throwf(vm, api, "privateKey is not an RSA private key in PKCS#1 or PKCS#8 DER")
	}
	return key
}

func parseRSAPrivateKey(der []byte) (*rsa.PrivateKey, bool) {
	if key, err := x509.ParsePKCS1PrivateKey(der); err == nil {
		return key, true
	}
	if key, err := x509.ParsePKCS8PrivateKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PrivateKey); ok {
			return rsaKey, true
		}
	}
	return nil, false
}

// rsaPublicKey parses an SPKI or PKCS#1 DER RSA public key, or takes the
// public half of a private key.
func rsaPublicKey(vm *goja.Runtime, api string, der []byte) *rsa.PublicKey {
	if key, err := x509.ParsePKIXPublicKey(der); err == nil {
		if rsaKey, ok := key.(*rsa.PublicKey); ok {
			return rsaKey
		}
	}
	if key, err := x509.ParsePKCS1PublicKey(der); err == nil {
		return key
	}
	if key, ok := parseRSAPrivateKey(der); ok {
		return &key.PublicKey
	}
	throwf(vm, api, "publicKey is not an RSA key in SPKI, PKCS#1, or PKCS#8 DER")
	return nil
}
