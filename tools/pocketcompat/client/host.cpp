// The firmware around CrossPoint's or CrossInk's unmodified sync client, on a
// computer: its settings, its SD card, and its HTTP client. build.sh compiles
// it once per firmware with the firmware's own client and document hash.
// Only loopback is reachable, so it can only talk to a test server.
//
//   <CrossPoint|CrossInk> auth
//   <CrossPoint|CrossInk> pull DOCUMENT
//   <CrossPoint|CrossInk> push DOCUMENT PROGRESS PERCENTAGE
//   <CrossPoint|CrossInk> hash FILE
//
// The account comes from POCKET_URL, POCKET_USER, and POCKET_PASSWORD, and
// the Server Type setting from POCKET_SERVER_TYPE (crosspoint, kosync, or
// other). Each command prints one JSON object. With POCKET_CAPTURE set, every
// request is appended to that file as a JSON line.
#include <ArduinoJson.h>
#include <KOReaderDocumentId.h>
#include <KOReaderSyncClient.h>
#include <KOReaderXPath.h>
#include <curl/curl.h>
#include <sys/stat.h>

#include <algorithm>
#include <cmath>
#include <cstdint>
#include <cstdio>
#include <cstdlib>
#include <cstring>
#include <fstream>
#include <functional>
#include <iostream>
#include <memory>
#include <string>
#include <vector>

#define LOG_DBG(...)
#define LOG_ERR(...)
#define LOG_WARN(...)
#define LOG_WRN(...)
#define LOG_INF(...)

namespace {
std::string env(const char* name) {
  const char* value = std::getenv(name);
  return value ? value : "";
}

// RFC 1321 MD5, for the credential key and the firmware's document hash.
class Md5 {
  uint32_t state[4] = {0x67452301, 0xefcdab89, 0x98badcfe, 0x10325476};
  uint64_t length = 0;
  uint8_t block[64] = {};
  size_t used = 0;
  static uint32_t rotate(uint32_t x, int c) { return (x << c) | (x >> (32 - c)); }
  void transform(const uint8_t* chunk) {
    static const uint32_t k[64] = {
        0xd76aa478, 0xe8c7b756, 0x242070db, 0xc1bdceee, 0xf57c0faf, 0x4787c62a, 0xa8304613, 0xfd469501,
        0x698098d8, 0x8b44f7af, 0xffff5bb1, 0x895cd7be, 0x6b901122, 0xfd987193, 0xa679438e, 0x49b40821,
        0xf61e2562, 0xc040b340, 0x265e5a51, 0xe9b6c7aa, 0xd62f105d, 0x02441453, 0xd8a1e681, 0xe7d3fbc8,
        0x21e1cde6, 0xc33707d6, 0xf4d50d87, 0x455a14ed, 0xa9e3e905, 0xfcefa3f8, 0x676f02d9, 0x8d2a4c8a,
        0xfffa3942, 0x8771f681, 0x6d9d6122, 0xfde5380c, 0xa4beea44, 0x4bdecfa9, 0xf6bb4b60, 0xbebfbc70,
        0x289b7ec6, 0xeaa127fa, 0xd4ef3085, 0x04881d05, 0xd9d4d039, 0xe6db99e5, 0x1fa27cf8, 0xc4ac5665,
        0xf4292244, 0x432aff97, 0xab9423a7, 0xfc93a039, 0x655b59c3, 0x8f0ccc92, 0xffeff47d, 0x85845dd1,
        0x6fa87e4f, 0xfe2ce6e0, 0xa3014314, 0x4e0811a1, 0xf7537e82, 0xbd3af235, 0x2ad7d2bb, 0xeb86d391};
    static const int r[64] = {7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 7, 12, 17, 22, 5, 9,  14, 20, 5, 9,
                              14, 20, 5, 9,  14, 20, 5, 9,  14, 20, 4, 11, 16, 23, 4, 11, 16, 23, 4, 11, 16, 23,
                              4, 11, 16, 23, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21, 6, 10, 15, 21};
    uint32_t w[16];
    for (int i = 0; i < 16; i++)
      w[i] = chunk[i * 4] | (chunk[i * 4 + 1] << 8) | (chunk[i * 4 + 2] << 16) | (uint32_t(chunk[i * 4 + 3]) << 24);
    uint32_t a = state[0], b = state[1], c = state[2], d = state[3];
    for (int i = 0; i < 64; i++) {
      uint32_t f;
      int g;
      if (i < 16) {
        f = (b & c) | (~b & d);
        g = i;
      } else if (i < 32) {
        f = (d & b) | (~d & c);
        g = (5 * i + 1) % 16;
      } else if (i < 48) {
        f = b ^ c ^ d;
        g = (3 * i + 5) % 16;
      } else {
        f = c ^ (b | ~d);
        g = (7 * i) % 16;
      }
      const uint32_t next = d;
      d = c;
      c = b;
      b = b + rotate(a + f + k[i] + w[g], r[i]);
      a = next;
    }
    state[0] += a;
    state[1] += b;
    state[2] += c;
    state[3] += d;
  }

 public:
  void add(const uint8_t* data, size_t size) {
    length += size;
    while (size > 0) {
      const size_t take = std::min(size, sizeof(block) - used);
      std::memcpy(block + used, data, take);
      used += take;
      data += take;
      size -= take;
      if (used == sizeof(block)) {
        transform(block);
        used = 0;
      }
    }
  }
  std::string hex() {
    const uint64_t bits = length * 8;
    const uint8_t pad = 0x80;
    add(&pad, 1);
    const uint8_t zero = 0;
    while (used != 56) add(&zero, 1);
    uint8_t tail[8];
    for (int i = 0; i < 8; i++) tail[i] = uint8_t(bits >> (8 * i));
    add(tail, 8);
    char out[33];
    for (int i = 0; i < 16; i++) std::snprintf(out + i * 2, 3, "%02x", uint8_t(state[i / 4] >> (8 * (i % 4))));
    return out;
  }
};

std::string md5Hex(const std::string& text) {
  Md5 md5;
  md5.add(reinterpret_cast<const uint8_t*>(text.data()), text.size());
  return md5.hex();
}

std::string encodeBase64(const std::string& in) {
  static const char* table = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";
  std::string out;
  size_t i = 0;
  for (; i + 2 < in.size(); i += 3) {
    const uint32_t n = (uint8_t(in[i]) << 16) | (uint8_t(in[i + 1]) << 8) | uint8_t(in[i + 2]);
    out += {table[n >> 18], table[(n >> 12) & 63], table[(n >> 6) & 63], table[n & 63]};
  }
  if (i + 1 == in.size()) {
    const uint32_t n = uint8_t(in[i]) << 16;
    out += {table[n >> 18], table[(n >> 12) & 63], '=', '='};
  } else if (i + 2 == in.size()) {
    const uint32_t n = (uint8_t(in[i]) << 16) | (uint8_t(in[i + 1]) << 8);
    out += {table[n >> 18], table[(n >> 12) & 63], table[(n >> 6) & 63], '='};
  }
  return out;
}
}  // namespace

// The firmware's MD5Builder, as the document hash uses it.
class MD5Builder {
  Md5 md5;
  std::string digest;

 public:
  void begin() { md5 = Md5(); }
  void add(const char* text) { md5.add(reinterpret_cast<const uint8_t*>(text), std::strlen(text)); }
  void add(const uint8_t* data, size_t size) { md5.add(data, size); }
  void calculate() { digest = md5.hex(); }
  std::string toString() const { return digest; }
};

// The SD card, as a folder: POCKET_SD, or the current one.
struct FsFile {
  std::FILE* file = nullptr;
  size_t fileSize() {
    const long at = std::ftell(file);
    std::fseek(file, 0, SEEK_END);
    const long size = std::ftell(file);
    std::fseek(file, at, SEEK_SET);
    return size < 0 ? 0 : size_t(size);
  }
  size_t write(const uint8_t* data, size_t size) { return std::fwrite(data, 1, size, file); }
  int read(void* data, size_t size) { return int(std::fread(data, 1, size, file)); }
  bool seekSet(size_t at) { return std::fseek(file, long(at), SEEK_SET) == 0; }
  bool sync() { return std::fflush(file) == 0; }
  bool close() {
    const bool ok = !file || std::fclose(file) == 0;
    file = nullptr;
    return ok;
  }
};
using HalFile = FsFile;

struct {
  std::string path(const char* at) {
    const std::string root = env("POCKET_SD");
    return root.empty() || at[0] != '/' || std::string(at).rfind(root, 0) == 0 ? at : root + at;
  }
  bool exists(const char* at) {
    struct stat info;
    return ::stat(path(at).c_str(), &info) == 0;
  }
  bool mkdir(const char* at) { return ::mkdir(path(at).c_str(), 0755) == 0 || exists(at); }
  void remove(const char* at) { std::remove(path(at).c_str()); }
  bool openFileForWrite(const char*, const char* at, FsFile& f) {
    f.file = std::fopen(path(at).c_str(), "w+b");
    return f.file != nullptr;
  }
  bool openFileForRead(const char*, const std::string& at, FsFile& f) { return openFileForRead("", at.c_str(), f); }
  bool openFileForRead(const char*, const char* at, FsFile& f) {
    f.file = std::fopen(path(at).c_str(), "rb");
    return f.file != nullptr;
  }
} Storage;

struct Header {
  std::string name, value;
};

// The firmware's sync settings, with Send Document Metadata on, as they start.
struct Credentials {
  std::string url = env("POCKET_URL"), user = env("POCKET_USER"), password = env("POCKET_PASSWORD");
  int serverType() {
    const std::string type = env("POCKET_SERVER_TYPE");
    return type == "kosync" ? 1 : type == "other" ? 2 : 0;
  }
  bool hasCredentials() { return !user.empty(); }
  const std::string& getUsername() { return user; }
  const std::string& getPassword() { return password; }
  std::string getMd5Password() { return md5Hex(password); }
  std::string getBasicAuthorization() { return "Basic " + encodeBase64(user + ":" + password); }
  std::string getBaseUrl() { return url; }
  bool supportsRichProgress() { return serverType() != 1; }
  bool supportsExtendedMetadata() { return serverType() == 2; }
  // CrossInk learns whether a server has its extensions from their answers;
  // Shisho's are 404s, so it never counts as supported.
  int getServerSupport() { return 0; }
  std::vector<Header> getCustomHeaders() { return {}; }
} KOREADER_STORE;

namespace freeink {
// FreeInk's HTTP client, over curl. It appends each request it sends to
// POCKET_CAPTURE.
class SecureHttpClient {
  CURL* handle = curl_easy_init();
  curl_slist* headers = nullptr;
  std::vector<Header> sent;
  std::string url, body;
  long status = 0;
  static size_t receive(char* data, size_t size, size_t n, void* self) {
    static_cast<SecureHttpClient*>(self)->body.append(data, size * n);
    return size * n;
  }
  void capture(const char* method, const std::string& content) {
    const std::string to = env("POCKET_CAPTURE");
    if (to.empty()) return;
    JsonDocument doc;
    doc["method"] = method;
    doc["url"] = url;
    for (const auto& h : sent) doc["headers"][h.name] = h.value;
    if (!content.empty()) doc["body"] = serialized(content);
    std::ofstream out(to, std::ios::app);
    serializeJson(doc, out);
    out << '\n';
  }

 public:
  using AbortCallback = std::function<bool()>;
  ~SecureHttpClient() {
    curl_easy_cleanup(handle);
    curl_slist_free_all(headers);
  }
  void end() {}
  void setInsecure() {}
  void setTimeout(int) {}
  bool begin(const std::string& to) {
    bool loopback = false;
    for (const char* prefix : {"http://localhost:", "http://127.0.0.1:"}) {
      const size_t start = std::strlen(prefix);
      if (to.rfind(prefix, 0) != 0) continue;
      const size_t slash = to.find_first_not_of("0123456789", start);
      loopback = slash != start && slash != std::string::npos && to[slash] == '/';
    }
    if (!handle || !loopback) return false;
    url = to;
    curl_easy_setopt(handle, CURLOPT_URL, url.c_str());
    curl_easy_setopt(handle, CURLOPT_PROXY, "");
    curl_easy_setopt(handle, CURLOPT_TIMEOUT, 5L);
    curl_easy_setopt(handle, CURLOPT_WRITEFUNCTION, receive);
    curl_easy_setopt(handle, CURLOPT_WRITEDATA, this);
    return true;
  }
  void addHeader(std::string name, std::string value) {
    sent.push_back({name, value});
    headers = curl_slist_append(headers, (name + ": " + value).c_str());
  }
  int sendRequest(const char* method, const std::string& content) {
    capture(method, content);
    curl_easy_setopt(handle, CURLOPT_HTTPHEADER, headers);
    curl_easy_setopt(handle, CURLOPT_CUSTOMREQUEST, method);
    if (!content.empty()) curl_easy_setopt(handle, CURLOPT_POSTFIELDS, content.c_str());
    if (curl_easy_perform(handle) != CURLE_OK) return -1;
    curl_easy_getinfo(handle, CURLINFO_RESPONSE_CODE, &status);
    return int(status);
  }
  int GET() { return sendRequest("GET", ""); }
  int getStatus() { return int(status); }
  bool responseComplete() { return status != 0; }
  const std::string& getString() { return body; }
  template <class F>
  int GET(F sink, AbortCallback = {}) {
    const int code = GET();
    return code < 0 || sink(reinterpret_cast<const uint8_t*>(body.data()), body.size()) ? code : -1;
  }
  template <class F>
  int sendRequest(const char* method, const uint8_t* data, size_t len, F sink, AbortCallback) {
    const int code = sendRequest(method, std::string(reinterpret_cast<const char*>(data), len));
    return code < 0 || sink(reinterpret_cast<const uint8_t*>(body.data()), body.size()) ? code : -1;
  }
};
}  // namespace freeink

#ifdef ci_CLIENT
#include "SyncJsonAllocator.h"
using String = std::string;
using std::make_unique;
#define makeUniqueNoThrow make_unique
#define tr(x) "host %d"
namespace base64 {
String encode(const char* text) { return encodeBase64(text); }
}  // namespace base64
namespace SyncServerSupport {
constexpr int SUPPORTED = 1;
}
namespace SyncLog {
struct Request {
  Request(const char*, const char*, int&) {}
  void finish(const char*) {}
};
}  // namespace SyncLog
struct {
  int getFreeHeap() { return 100000; }
  int getMaxAllocHeap() { return 50000; }
} ESP;
void applyCustomHttpHeaders(freeink::SecureHttpClient&, const std::vector<Header>&) {}
bool KOReaderSyncClient::readerId(char*, size_t) { return false; }
struct ScopedCleanup {
  std::function<void()> f;
  ~ScopedCleanup() { f(); }
};
namespace serialization {
struct JsonFileReader {
  FsFile& file;
  int read() {
    unsigned char ch;
    return file.read(&ch, 1) == 1 ? ch : -1;
  }
  size_t readBytes(char* p, size_t n) { return file.read(p, n); }
  bool failed() { return false; }
};
}  // namespace serialization
constexpr const char* FIRMWARE = "CrossInk";
#else
namespace HalMemory {
struct Heap {
  size_t freeBytes, largestBlockBytes;
};
Heap getDefaultHeap() { return {100000, 50000}; }
}  // namespace HalMemory
struct {
  int getFreeHeap() { return 100000; }
} ESP;
constexpr const char* FIRMWARE = "CrossPoint";
#endif
#include "client.inc"
#include "document.inc"

namespace {
const char* resultName(KOReaderSyncClient::Error error) {
  switch (error) {
    case KOReaderSyncClient::OK:
      return "ok";
    case KOReaderSyncClient::NOT_FOUND:
      return "no-remote-progress";
    case KOReaderSyncClient::AUTH_FAILED:
      return "auth-failed";
    case KOReaderSyncClient::NETWORK_ERROR:
      return "network-error";
    case KOReaderSyncClient::SERVER_ERROR:
      return "server-error";
    case KOReaderSyncClient::JSON_ERROR:
      return "json-error";
    default:
      return "other-error";
  }
}

int print(KOReaderSyncClient::Error error, const KOReaderProgress* progress = nullptr) {
  JsonDocument out;
  out["result"] = resultName(error);
  out["http"] = KOReaderSyncClient::lastHttpCode;
  if (progress) {
    out["progress"] = progress->progress;
    out["percentage"] = progress->percentage;
    out["device"] = progress->device;
    out["device_id"] = progress->deviceId;
    out["timestamp"] = progress->timestamp;
  }
  serializeJson(out, std::cout);
  std::cout << '\n';
  return 0;
}
}  // namespace

int main(int argc, char** argv) {
  using Client = KOReaderSyncClient;
  const std::string op = argc > 1 ? argv[1] : "";
  if (op == "auth") return print(Client::authenticate());
  if (op == "hash" && argc == 3) {
    JsonDocument out;
    out["hash"] = KOReaderDocumentId::calculate(argv[2]);
    serializeJson(out, std::cout);
    std::cout << '\n';
    return 0;
  }
  if (op == "pull" && argc == 3) {
    KOReaderProgress remote{};
    const Client::Error result = Client::getProgress(argv[2], remote);
    return print(result, result == Client::OK ? &remote : nullptr);
  }
  if (op == "push" && argc == 5) {
    // What each firmware sends on its own, as its sync screen and sync on
    // sleep fill it in: the position, the book's name with Send Document
    // Metadata on, and a rich position unless the Server Type is KOSync.
    KOReaderProgress local{};
    local.document = argv[2];
    local.progress = argv[3];
    local.percentage = std::strtof(argv[4], nullptr);
    local.device = FIRMWARE;
    local.metadata = KOReaderMetadata{};
    local.metadata->filename = "book.epub";
    local.metadata->title = env("POCKET_TITLE");
    local.metadata->authors = env("POCKET_AUTHORS");
    if (KOREADER_STORE.supportsRichProgress()) {
      KOReaderRichPosition rich;
      rich.pctQ = uint32_t(local.percentage * 1000000.0f + 0.5f);
      rich.spineIndex = 3;
      rich.pageNumber = 2;
      rich.totalPages = 10;
      if (local.progress.size() <= 120) rich.xpath = local.progress;
      local.position = rich;
    }
    return print(Client::updateProgress(local));
  }
  std::cerr << "usage: " << argv[0] << " auth | pull DOCUMENT | push DOCUMENT PROGRESS PERCENTAGE | hash FILE\n";
  return 2;
}
