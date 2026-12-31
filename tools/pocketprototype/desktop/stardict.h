#pragma once
#include <zlib.h>
#include <array>
#include <vector>
#include <cstring>
#include <filesystem>
#include <fstream>
#include <memory>
#include <stdexcept>
#include <string>

// StarDict's variable-length index stays on disk. A sparse table of byte
// offsets permits binary search followed by one short sequential scan.
class StarDict {
  using File = std::unique_ptr<FILE, decltype(&fclose)>;
  File index{nullptr, fclose}, data{nullptr, fclose};
  std::array<uint32_t, 4096> blocks{};
  uint32_t blockCount = 0;
  char type = 0;
  struct Entry {
    std::string key;
    uint32_t offset, size;
  };
  static void valid(bool ok) {
    if (!ok) throw std::runtime_error("Invalid or unsupported StarDict dictionary");
  }
  static uint32_t number(const std::string& value) {
    uint64_t result = 0;
    for (unsigned char c : value) {
      valid(c >= '0' && c <= '9');
      result = result*10 + c-'0';
      valid(result <= UINT32_MAX);
    }
    return uint32_t(result);
  }
  uint32_t uint32() {
    uint32_t n = 0;
    for (int i = 0; i < 4; ++i) {
      int c = getc(index.get());
      valid(c != EOF);
      n = n*256 + c;
    }
    return n;
  }
  Entry read() {
    Entry e;
    for (;;) {
      int c = getc(index.get());
      valid(c != EOF && e.key.size() < 256);
      if (!c) break;
      e.key += char(c >= 'A' && c <= 'Z' ? c+32 : c);
    }
    valid(!e.key.empty());
    e.offset = uint32();
    e.size = uint32();
    return e;
  }
  void seek(uint32_t i) {
    valid(fseek(index.get(), blocks[i], SEEK_SET) == 0);
  }
  // Dictzip stores independently restartable DEFLATE chunks in a gzip
  // extra field. Retain one file offset per chunk, never the full text.
  std::vector<uint32_t> offsets;
  uint32_t chunkSize = 0;
  int byte() {
    int c = getc(data.get());
    valid(c != EOF);
    return c;
  }
  uint32_t little16() {
    uint32_t low = byte();
    return low + 256*byte();
  }
  long dictzip(const std::filesystem::path& path) {
    data.reset(fopen(path.c_str(), "rb"));
    valid(data && little16() == 0x8b1f && byte() == 8);
    const auto flags = byte();
    if (!(flags & 4)) return 0;
    valid(fseek(data.get(),6,SEEK_CUR)==0);
    auto extra = little16();
    if (extra < 10 || little16() != 0x4152) return 0;
    valid(little16() == extra-4 && little16() == 1);
    chunkSize = little16();
    const auto chunks = little16();
    valid(chunkSize && chunks && extra == 10+2*chunks && chunks <= 8192);
    offsets.resize(chunks+1);
    for (unsigned i=1; i<=chunks; ++i) offsets[i] = offsets[i-1] + little16();
    for (int flag : {8,16}) if (flags & flag) {
      unsigned length = 0;
      while (byte()) valid(++length <= 4096);
    }
    if (flags & 2) little16();
    long header = ftell(data.get());
    valid(header > 0 && fseek(data.get(),-4,SEEK_END)==0 && ftell(data.get()) >= header+offsets.back()+4);
    for (auto& pos : offsets) pos += header;
    uint32_t length = little16();
    length += little16()<<16;
    valid(length <= chunks*chunkSize && length > (chunks-1)*chunkSize);
    return length;
  }

  std::string definition(const Entry& e) {
    std::string value(std::min(e.size, uint32_t(8192)), '\0');
    if (!chunkSize) {
      valid(fseek(data.get(),e.offset,SEEK_SET)==0);
      valid(fread(value.data(),1,value.size(),data.get())==value.size());
      return value;
    }
    size_t copied = 0;
    std::array<uint8_t,2048> input,output;
    while (copied < value.size()) {
      size_t pos = e.offset+copied, i = pos/chunkSize, skip = pos%chunkSize;
      valid(i+1 < offsets.size() && fseek(data.get(),offsets[i],SEEK_SET)==0);
      uint32_t left = offsets[i+1]-offsets[i];
      size_t need = std::min(value.size()-copied,chunkSize-skip);
      z_stream z{};
      valid(inflateInit2(&z,-MAX_WBITS)==Z_OK);
      struct Cleanup { z_stream* stream; ~Cleanup(){inflateEnd(stream);} } cleanup{&z};
      while (need) {
        if (!z.avail_in && left) {
          z.avail_in = std::min<size_t>(left,input.size());
          valid(fread(input.data(),1,z.avail_in,data.get())==z.avail_in);
          left -= z.avail_in;
          z.next_in = input.data();
        }
        z.next_out = output.data();
        z.avail_out = output.size();
        const auto status = inflate(&z,Z_NO_FLUSH);
        valid(status == Z_OK || status == Z_STREAM_END);
        const size_t produced = output.size()-z.avail_out;
        size_t ignore = std::min(skip,produced);
        skip -= ignore;
        size_t n = std::min(need,produced-ignore);
        std::memcpy(value.data()+copied,output.data()+ignore,n);
        copied += n;
        need -= n;
        valid(!need || status != Z_STREAM_END);
      }
    }
    return value;
  }

  void unpack(const std::filesystem::path& path) {
    // A desktop-only substitute for preparing a seekable file during import.
    std::unique_ptr<gzFile_s, decltype(&gzclose)> in(gzopen(path.c_str(), "rb"), gzclose);
    data.reset(tmpfile());
    valid(in && data && !gzdirect(in.get()));
    std::array<char,16384> chunk;
    uint64_t total = 0;
    for (;;) {
      int n = gzread(in.get(), chunk.data(), chunk.size());
      valid(n >= 0);
      if (!n) break;
      total += n;
      valid(total <= 512*1024*1024 && fwrite(chunk.data(), 1, n, data.get()) == size_t(n));
    }
    valid(gzclose(in.release()) == Z_OK);
  }

 public:
  bool compressed() const { return chunkSize != 0; }
  size_t bytes() const { return sizeof(blocks)+offsets.capacity()*sizeof(uint32_t); }
  explicit StarDict(std::filesystem::path path) {
    std::ifstream info(path);
    std::string line;
    valid(std::getline(info,line) && line.find("StarDict's dict ifo file") == 0);
    uint32_t count = 0, length = 0;
    while (std::getline(info,line)) {
      if (!line.empty() && line.back() == '\r') line.pop_back();
      auto split = line.find('=');
      if (split == std::string::npos) continue;
      auto key = line.substr(0, split), value = line.substr(split+1);
      if (key == "wordcount") count = number(value);
      if (key == "idxfilesize") length = number(value);
      if (key == "idxoffsetbits") valid(value == "32");
      if (key == "sametypesequence") {
        valid(value == "m" || value == "h" || value == "g");
        type = value.front();
      }
    }
    valid(count && count <= 5000000 && length && length < 0x80000000);
    index.reset(fopen(path.replace_extension(".idx").c_str(), "rb"));
    valid(index && std::filesystem::file_size(path) == length);
    data.reset(fopen(path.replace_extension(".dict").c_str(), "rb"));
    long end = 0;
    if (!data) {
      end = dictzip(path.replace_extension(".dict.dz"));
      if (!end) unpack(path);
    }
    if (!end) {
      valid(fseek(data.get(),0,SEEK_END)==0);
      end = ftell(data.get());
    }
    valid(end > 0);
    const unsigned stride = (count+blocks.size()-1)/blocks.size();
    std::string previous;
    for (unsigned i = 0; i < count; ++i) {
      if (!(i%stride)) blocks[blockCount++] = uint32_t(ftell(index.get()));
      auto e = read();
      valid(e.key >= previous && uint64_t(e.offset)+e.size <= uint64_t(end));
      previous = std::move(e.key);
    }
    valid(ftell(index.get()) == length);
  }

  std::string find(const std::string& key, bool probe = false) {
    unsigned lo = 0, hi = blockCount;
    while (lo+1 < hi) {
      unsigned mid = (lo+hi)/2;
      seek(mid);
      if (read().key < key) lo = mid;
      else hi = mid;
    }
    seek(lo);
    for (;;) {
      const Entry e = read();
      if (e.key > key) return {};
      if (e.key == key) {
        if (probe) return "yes";
        auto value = definition(e);
        if (value.empty()) return {};
        char kind = type ? type : value[0];
        if (!type) value.erase(0,1);
        if (kind != 'm' && kind != 'h' && kind != 'g') return {};
        std::string text;
        bool markup = false;
        for (char c : value) {
          if (!c) break;
          if (kind != 'm' && c == '<') markup = true;
          if (!markup) text += c;
          if (markup && c == '>') { markup = false; text += ' '; }
        }
        if (kind != 'm') {
          // Decode after removing markup so escaped angle brackets stay visible.
          const char* names[] = {"&nbsp;", "&lt;", "&gt;", "&quot;", "&apos;", "&#39;", "&amp;"};
          const char* values[] = {" ", "<", ">", "\"", "'", "'", "&"};
          for (unsigned i = 0; i < sizeof(names)/sizeof(*names); ++i) {
            size_t at = 0;
            while ((at = text.find(names[i],at)) != std::string::npos) {
              text.replace(at,std::strlen(names[i]),values[i]);
              ++at;
            }
          }
        }
        return text;
      }
      if (hi < blockCount && ftell(index.get()) > blocks[hi]) return {};
      int c = getc(index.get());
      if (c == EOF) return {};
      ungetc(c,index.get());
    }
  }
};
