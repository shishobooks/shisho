#pragma once
#include <cstdint>
#include <algorithm>
#include <cstring>
#include <mbedtls/pk.h>
#include <mbedtls/sha256.h>

namespace release {
constexpr unsigned header = 128;

inline bool verifySignature(const char* key, const uint8_t* h) {
  mbedtls_pk_context pk;
  mbedtls_pk_init(&pk);
  uint8_t digest[32];
  bool valid = h[52] > 0 && h[52] <= 72 &&
      mbedtls_pk_parse_public_key(&pk, reinterpret_cast<const uint8_t*>(key), strlen(key)+1) == 0 &&
      mbedtls_pk_can_do(&pk, MBEDTLS_PK_ECDSA) &&
      mbedtls_sha256(h, 52, digest, 0) == 0 &&
      mbedtls_pk_verify(&pk, MBEDTLS_MD_SHA256, digest, sizeof digest, h+53, h[52]) == 0;
  mbedtls_pk_free(&pk);
  return valid;
}


inline bool matchesTarget(const uint8_t* h, uint32_t current, uint32_t& size) {
  uint32_t version;
  memcpy(&version, h+12, 4);
  memcpy(&size, h+16, 4);
  return !memcmp(h, "A4PQ-117-v1", 12) && version > current &&
         size >= 32 && size <= 0x500000 - 4096;
}
}  // namespace release
