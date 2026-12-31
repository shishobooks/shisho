// Only the test server on loopback is reachable. Never use real credentials.
#include <ArduinoJson.h>
#include <KOReaderSyncClient.h>
#include <KOReaderXPath.h>
#include <curl/curl.h>
#include <algorithm>
#include <cmath>
#include <functional>
#include <iostream>
#include <memory>
#include <string>
#include <vector>
#define LOG_DBG(...)
#define LOG_ERR(...)
#define LOG_WARN(...)
#define LOG_WRN(...)

struct Header { std::string name, value; };
struct Credentials {
  std::string url, user, password, digest, encoded;
  bool hasCredentials() { return !user.empty(); }
  std::string getUsername() { return user; }
  std::string getPassword() { return password; }
  std::string getMd5Password() { return digest; }
  std::string getBasicAuthorization() { return "Basic " + encoded; }
  std::string getBaseUrl() { return url; }
  bool supportsRichProgress() { return false; }
  bool supportsExtendedMetadata() { return false; }
  int getServerSupport() { return 0; }
  std::vector<Header> getCustomHeaders() { return {}; }
} KOREADER_STORE;

namespace freeink {
class SecureHttpClient {
  CURL* handle = curl_easy_init();
  curl_slist* headers = nullptr;
  std::string body;
  long status = 0;
  static size_t receive(char* data, size_t size, size_t n, void* self) {
    static_cast<SecureHttpClient*>(self)->body.append(data, size*n);
    return size*n;
  }
 public:
  using AbortCallback = std::function<bool()>;
  ~SecureHttpClient() { curl_easy_cleanup(handle); curl_slist_free_all(headers); }
  void end() {}
  void setInsecure() {}
  void setTimeout(int) {}
  bool begin(const std::string& url) {
    if (!handle || !url.starts_with("http://localhost:")) return false;
    const auto slash = url.find_first_not_of("0123456789", 17);
    if (slash == 17 || slash == std::string::npos || url[slash] != '/') return false;
    curl_easy_setopt(handle, CURLOPT_URL, url.c_str());
    curl_easy_setopt(handle, CURLOPT_PROXY, "");
    curl_easy_setopt(handle, CURLOPT_TIMEOUT, 5L);
    curl_easy_setopt(handle, CURLOPT_WRITEFUNCTION, receive);
    curl_easy_setopt(handle, CURLOPT_WRITEDATA, this);
    return true;
  }
  void addHeader(std::string name, std::string value) {
    headers = curl_slist_append(headers, (name+": "+value).c_str());
  }
  int sendRequest(const char* method, const std::string& content) {
    if (std::string(method) == "PUT") std::cout << content << '\n';
    curl_easy_setopt(handle, CURLOPT_HTTPHEADER, headers);
    curl_easy_setopt(handle, CURLOPT_CUSTOMREQUEST, method);
    if (!content.empty()) curl_easy_setopt(handle, CURLOPT_POSTFIELDS, content.c_str());
    if (curl_easy_perform(handle) != CURLE_OK) return -1;
    curl_easy_getinfo(handle, CURLINFO_RESPONSE_CODE, &status);
    return status;
  }
  int GET() { return sendRequest("GET", ""); }
  int getStatus() { return status; }
  bool responseComplete() { return status != 0; }
  const std::string& getString() { return body; }
  template<class F> int GET(F sink, AbortCallback = {}) {
    int code = GET();
    return sink(reinterpret_cast<const uint8_t*>(body.data()),body.size()) ? code : -1;
  }
  template<class F> int sendRequest(const char* method, const uint8_t* data, size_t len, F sink, AbortCallback) {
    int code = sendRequest(method, std::string(reinterpret_cast<const char*>(data),len));
    return sink(reinterpret_cast<const uint8_t*>(body.data()),body.size()) ? code : -1;
  }
};
}

#ifdef ci_CLIENT
#include "SyncJsonAllocator.h"
using String = std::string;
using std::make_unique;
#define makeUniqueNoThrow make_unique
#define tr(x) "host %d"
namespace base64 { String encode(const char*) { return KOREADER_STORE.encoded; } }
namespace SyncServerSupport { constexpr int SUPPORTED = 1; }
namespace SyncLog { struct Request { Request(const char*, const char*, int&) {} void finish(const char*) {} }; }
struct { int getFreeHeap(){return 100000;} int getMaxAllocHeap(){return 50000;} } ESP;
void applyCustomHttpHeaders(freeink::SecureHttpClient&, const std::vector<Header>&) {}
bool KOReaderSyncClient::readerId(char*, size_t) { return false; }
struct ScopedCleanup { std::function<void()> f; ~ScopedCleanup() { f(); } };
struct FsFile {
  static inline std::string data;
  size_t pos = 0;
  size_t write(const uint8_t* p, size_t n) { data.append((const char*)p,n); return n; }
  size_t read(void* p, size_t n) { n = std::min(n,data.size()-pos); memcpy(p,data.data()+pos,n); pos+=n; return n; }
  bool close(){return true;}
  bool sync(){return true;}
  bool seekSet(size_t i){pos=i; return true;}
};
struct {
  bool exists(const char*){return true;}
  bool mkdir(const char*){return true;}
  void remove(const char*){FsFile::data.clear();}
  bool openFileForWrite(const char*,const char*,FsFile&){FsFile::data.clear();return true;}
  bool openFileForRead(const char*,const char*,FsFile&){return true;}
} Storage;
namespace serialization {
struct JsonFileReader {
  FsFile& file;
  int read(){ unsigned char ch; return file.read(&ch,1) ? ch : -1; }
  size_t readBytes(char* p,size_t n){return file.read(p,n);}
  bool failed(){return false;}
};
}
#else
namespace HalMemory {
struct Heap { size_t freeBytes, largestBlockBytes; };
Heap getDefaultHeap(){return {100000,50000};}
}
#endif
#include "client.inc"

int main() {
  using Client = KOReaderSyncClient;
  auto& c = KOREADER_STORE;
  KOReaderProgress p{}, result{};
  std::string op;
  for (auto* field : {&c.url,&c.user,&c.password,&c.digest,&c.encoded,&p.document,&op,&p.progress})
    if (!std::getline(std::cin,*field)) return 1;
  if (Client::authenticate()!=Client::OK) return 2;
  p.percentage = 0.42f;
#ifdef ci_CLIENT
  p.device = "CrossInk";
#else
  p.device = "CrossPoint";
#endif
  if (op == "push" && Client::updateProgress(p)!=Client::OK) return 3;
  if (Client::getProgress(p.document,result)!=Client::OK) return 4;
  if (std::abs(result.percentage-0.42f)>0.0001 || result.timestamp<=0) return 5;
  std::cout << result.progress << '\n';
}
