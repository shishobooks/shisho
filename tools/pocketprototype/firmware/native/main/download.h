#pragma once
#include <esp_http_client.h>
#include "release.h"

namespace download {
using release::header;
inline bool readExact(esp_http_client_handle_t http, uint8_t* dest, unsigned n) {
  while (n) {
    int got = esp_http_client_read(http, reinterpret_cast<char*>(dest), n);
    if (got <= 0) return false;
    dest += got;
    n -= got;
  }
  return true;
}

template<class Sink>
const char* receive(esp_http_client_handle_t http, const char* key, Sink& sink, uint32_t current = 1) {
  if (esp_http_client_open(http, 0) != ESP_OK) return "connection failed";
  const auto length = esp_http_client_fetch_headers(http);
  uint8_t h[header];
  if (length <= header || esp_http_client_get_status_code(http) != 200 ||
      esp_http_client_is_chunked_response(http) || !readExact(http, h, header)) return "response rejected";
  if (!release::verifySignature(key, h)) return "signature rejected";
  uint32_t size;
  if (!release::matchesTarget(h, current, size) || length != header + size) return "target rejected";

  uint32_t version;
  memcpy(&version,h+12,4);
  if (version != current+1) return "target rejected";
  if (!sink.begin(size)) return "begin failed";
  mbedtls_sha256_context hash;
  mbedtls_sha256_init(&hash);
  bool ok = mbedtls_sha256_starts(&hash, 0) == 0;
  uint8_t chunk[2048], digest[32];
  while (ok && size) {
    const unsigned n = std::min<unsigned>(sizeof chunk, size);
    ok = readExact(http, chunk, n) && mbedtls_sha256_update(&hash, chunk, n) == 0 &&
         sink.write(chunk, n);
    size -= n;
  }
  ok = ok && esp_http_client_is_complete_data_received(http) && mbedtls_sha256_finish(&hash, digest) == 0;
  mbedtls_sha256_free(&hash);
  if (!ok || memcmp(h+20, digest, 32)) {
    sink.cancel();
    return ok ? "digest rejected" : "transfer failed";
  }
  return sink.finish();
}
}  // namespace download
